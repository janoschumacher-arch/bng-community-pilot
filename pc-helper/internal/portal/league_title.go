package portal

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
)

var (
	ErrLeagueTitleChanged     = errors.New("Die Titelvergabe ist nicht mehr aktuell. Lade „Meine Liga“ erneut.")
	ErrLeagueTitleUnconfirmed = errors.New("Die Änderung ist nicht bestätigt. Prüfe die Titelvergabe in „Meine Liga“.")
)

func ValidTitleRef(s string) bool {
	return gameRef.MatchString(s)
}

// The public pair identifies both players. An appointment can also be
// visible to a reviewer, so its presence alone never proves participation.
func (p personalTitleReply) titleRoles(player, holder int64, v *LeaguePersonalTitle) bool {
	o := p.Own
	if o.Reserved == nil || o.Alternate == nil || o.Qualifying == nil {
		return false
	}
	v.IsReserved, v.Alternate, v.Qualifying = *o.Reserved, *o.Alternate, *o.Qualifying
	if v.IsReserved && (v.Reserved == 0 || holder != 0 || v.CanApply) {
		return false
	}
	if v.Phase != "assigned" {
		return string(p.Pair) == "null" && p.Appointment == nil && !v.Alternate && !v.Qualifying &&
			(!v.IsReserved || v.Status == "" && (v.Phase == "vacancy" || v.Phase == "signup"))
	}
	var pair struct {
		ID        string
		A, B      int64
		Qualifier *bool
	}
	if json.Unmarshal(p.Pair, &pair) != nil || !idPattern.MatchString(pair.ID) || pair.Qualifier == nil ||
		pair.A < 1 || pair.B < 1 || pair.A >= 1<<53 || pair.B >= 1<<53 || pair.A == pair.B ||
		holder != 0 && (holder != pair.B || *pair.Qualifier) {
		return false
	}
	playing := player == pair.A || player == pair.B
	if playing || p.Appointment != nil {
		var slot struct {
			ID                    string
			A, B                  int64
			Participant, Official *bool
		}
		if json.Unmarshal(p.Appointment, &slot) != nil || slot.ID != pair.ID || slot.A != pair.A || slot.B != pair.B ||
			slot.Participant == nil || *slot.Participant != playing || slot.Official == nil || *slot.Official == playing {
			return false
		}
	}
	if v.Alternate && (playing || v.Qualifying || v.IsReserved) ||
		v.Qualifying && (playing || v.IsReserved || !*pair.Qualifier) ||
		v.IsReserved && playing == *pair.Qualifier {
		return false
	}
	v.Participant = playing
	if v.Until != 0 || v.CanApply {
		return false
	}
	if playing {
		v.Appointment = p.appointment(player, pair.A, pair.B, v.UnderReview)
	}
	return true
}

// Legacy responses may be shown, but cannot authorize a command. Timers
// and eligibility come from the portal. Do not infer them from the PC clock.
func (p personalTitleReply) linkTitle(s *personalSnapshot, token string) {
	v, o := &s.view.Title, p.Own
	holder, _ := personalNumber(p.Champion) // checked by view
	if !p.titleRoles(s.profile.Player.ID, holder, v) || !idPattern.MatchString(p.Race) ||
		s.view.Champion || v.UnderReview || v.DefensePaused || v.VacationUntil != 0 ||
		o.Available == nil || !*o.Available || o.Allowed == nil || !*o.Allowed ||
		o.ReturningTitle == nil || *o.ReturningTitle || o.WaitingForReturn == nil || *o.WaitingForReturn ||
		o.Banned == nil || *o.Banned < 0 || *o.Banned > 8640000000000000 ||
		o.ProtectedUntil == nil || *o.ProtectedUntil != v.ProtectedUntil ||
		(v.Status == "" && string(o.Status) != "null") {
		return
	}
	if v.Phase == "assigned" {
		// An application can immediately create a pairing. This snapshot
		// can confirm it, but must never offer the pre-assignment actions.
		s.race, s.holder = p.Race, holder
		return
	}
	if v.IsReserved != (o.ReservedUntil != nil) ||
		o.ReservedUntil != nil && (*o.ReservedUntil <= 0 || *o.ReservedUntil > 8640000000000000) ||
		(v.Phase == "idle" || v.Phase == "priority") != (holder != 0) ||
		(v.Phase == "idle") != (v.Until == 0) || v.Reserved != 0 && v.Phase != "vacancy" && v.Phase != "signup" {
		return
	}
	switch v.Phase {
	case "opening", "signup":
		if v.Status != "" && v.Status != "yes" {
			return
		}
	case "idle":
		if v.Count != 0 || v.Status != "" || v.CanApply && !v.Regular {
			return
		}
	case "priority", "vacancy":
		if v.CanApply && v.Status != "waiting" {
			return
		}
	default:
		return
	}
	s.race, s.holder = p.Race, holder
	base := *v // The second reference must not depend on the first.
	sign := func(action string) string {
		mac := hmac.New(sha256.New, []byte(token))
		if err := json.NewEncoder(mac).Encode([]any{"bngpilot/league-title/v1", action, s.profile.Player,
			p.Mode, p.Race, holder, base, o}); err != nil {
			return ""
		}
		return hex.EncodeToString(mac.Sum(nil))
	}
	switch {
	case v.IsReserved:
		v.ReleaseRef = sign("release")
	case v.Status == "yes":
		v.WithdrawRef = sign("withdraw")
	case v.CanApply:
		v.ApplyRef = sign("apply")
		if v.Status == "waiting" {
			v.PassRef = sign("pass")
		}
	}
}

func (v LeaguePersonalTitle) titleRef(action string) string {
	switch action {
	case "apply":
		return v.ApplyRef
	case "pass":
		return v.PassRef
	case "withdraw":
		return v.WithdrawRef
	case "release":
		return v.ReleaseRef
	}
	return ""
}

func (s *personalSnapshot) confirmsTitle(before *personalSnapshot, action string) bool {
	if s.race == "" || s.race != before.race || s.holder != before.holder || s.profile.Player != before.profile.Player {
		return false
	}
	v, prior := s.view.Title, before.view.Title
	if v.Phase != prior.Phase && v.Phase != "assigned" && !(prior.Phase == "idle" && v.Phase == "priority") {
		return false
	}
	inDraw := v.Participant || v.Alternate || v.Qualifying
	if action == "apply" {
		return v.Status == "yes" && !v.CanApply && !v.IsReserved && inDraw == (v.Phase == "assigned")
	}
	if inDraw || v.IsReserved {
		return false
	}
	switch action {
	case "pass":
		return v.Status == "pass"
	case "withdraw":
		if prior.Phase == "opening" || prior.Phase == "signup" {
			return v.Status == ""
		}
		return v.Status == "pass"
	case "release":
		return v.Status == "" && v.Reserved < prior.Reserved
	}
	return false
}

// LeagueTitle sends a single command for an unassigned race. No duel ID
// or raw race key can be supplied by the desktop. A lost reply is final for
// this invocation, even if the portal may have completed the action.
func (c *Client) LeagueTitle(ctx context.Context, token, account, mode, action, ref string) (*LeaguePersonal, error) {
	if !ValidTitleRef(ref) || (action != "apply" && action != "pass" && action != "withdraw" && action != "release") {
		return nil, c.protocol("ungültige Auswahl zur Titelvergabe")
	}
	before, err := c.readPersonal(ctx, token, account, mode)
	if err != nil {
		return nil, err
	}
	if before.race == "" || !hmac.Equal([]byte(ref), []byte(before.view.Title.titleRef(action))) {
		return nil, ErrLeagueTitleChanged
	}
	wire := action
	if action == "release" {
		wire = "withdraw"
	}
	body := map[string]string{"mode": mode, "action": wire, "race": before.race}
	after, err := c.postTitle(ctx, token, account, mode, body)
	if err != nil {
		return nil, err
	}
	if !after.confirmsTitle(before, action) {
		return nil, ErrLeagueTitleUnconfirmed
	}
	return &after.view, nil
}

// A single validated mutation, followed only by authenticated reads.
func (c *Client) postTitle(ctx context.Context, token, account, mode string, body map[string]string) (*personalSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var reply struct {
		Location string `json:"location"`
	}
	if err := c.callQuery(ctx, http.MethodPost, "/api/client/league/title", nil, token, body, &reply); err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status >= 400 && api.Status < 500 {
			return nil, err
		}
		return nil, errors.Join(ErrLeagueTitleUnconfirmed, err)
	}
	if reply.Location != "/league/title?mode="+mode {
		return nil, errors.Join(ErrLeagueTitleUnconfirmed, c.protocol("unerwartete Bestätigung der Titelvergabe"))
	}
	after, err := c.readPersonal(ctx, token, account, mode)
	if err != nil {
		return nil, errors.Join(ErrLeagueTitleUnconfirmed, err)
	}
	return after, nil
}
