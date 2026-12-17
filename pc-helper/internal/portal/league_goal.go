package portal

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// ErrLeagueGoalChanged is a refusal before sending. After an uncertain
// write, refresh the personal view instead of repeating the command.
var (
	ErrLeagueGoalChanged     = errors.New("Die Zielauswahl ist nicht mehr aktuell. Lade „Meine Liga“ erneut.")
	ErrLeagueGoalUnconfirmed = errors.New("Die Änderung des Ziels ist nicht bestätigt. Prüfe den Stand in „Meine Liga“.")
)

func ValidGoalRef(s string) bool {
	return gameRef.MatchString(s) // Same wire format, different HMAC domain.
}

// Only the choices produced by awards.inventory may become POST fields.
func (g personalGoalReply) validFor(mode string, player int64) bool {
	if g.Mode == "both" {
		return g.Key == "both" && g.Target == 0
	}
	kind, local := strings.CutPrefix(g.Key, mode+":")
	if g.Mode != mode || !local || g.Target < 0 || g.Target >= 1<<53 {
		return false
	}
	switch kind {
	case "start", "win", "again", "comeback", "giant", "champion", "defense":
		return g.Target == 0
	case "games", "field", "run":
		return g.Target > 0
	}
	rival, ok := strings.CutPrefix(kind, "pair:")
	id, err := strconv.ParseInt(rival, 10, 64)
	return ok && err == nil && id > 0 && id < 1<<53 && id != player &&
		strconv.FormatInt(id, 10) == rival && g.Target > 0
}

func (s *personalSnapshot) selectedGoal() string {
	for i, g := range s.view.Goals {
		if g.Selected {
			return s.profile.Private.Goals[i].Key
		}
	}
	return ""
}

func (s *personalSnapshot) linkGoals(token string) bool {
	// Bind the complete ordered list, including private rival and tier
	// targets, once. Derive a separate opaque selector for each action.
	p := &s.profile
	selected := s.selectedGoal()
	mac := hmac.New(sha256.New, []byte(token))
	if err := json.NewEncoder(mac).Encode([]any{"bngpilot/league-goal/v1", p.Player.ID, p.Player.Name,
		p.Mode, *p.Private.Revision, p.Private.Goals, selected}); err != nil {
		return false
	}
	scope := mac.Sum(nil)
	ref := func(key string) string {
		m := hmac.New(sha256.New, scope)
		m.Write([]byte(key))
		return hex.EncodeToString(m.Sum(nil))
	}
	for i, g := range p.Private.Goals {
		s.view.Goals[i].Ref = ref(g.Key)
	}
	if selected != "" {
		s.view.ClearRef = ref("")
	}
	return true
}

func (s *personalSnapshot) goalChoice(ref string) (string, bool) {
	if s.view.ClearRef != "" && hmac.Equal([]byte(ref), []byte(s.view.ClearRef)) {
		return "", true
	}
	for i, g := range s.view.Goals {
		if !g.Selected && hmac.Equal([]byte(ref), []byte(g.Ref)) {
			return s.profile.Private.Goals[i].Key, true
		}
	}
	return "", false
}

// LeagueGoal resolves the choice against a fresh authenticated profile.
// profiles.act accepts no revision for goal. profiles.put increments it once
// and discards any pending profile draft, even on an unchanged selection.
func (c *Client) LeagueGoal(ctx context.Context, token, account, mode, ref string) (*LeaguePersonal, error) {
	if !ValidGoalRef(ref) {
		return nil, c.protocol("ungültige Zielauswahl")
	}
	before, err := c.readPersonalProfile(ctx, token, account, mode)
	if err != nil {
		return nil, err
	}
	key, ok := before.goalChoice(ref)
	revision := *before.profile.Private.Revision
	if !ok || revision == 1<<53-1 {
		return nil, ErrLeagueGoalChanged
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	body := map[string]string{"mode": mode, "action": "goal", "goal": key}
	var reply struct {
		Location string `json:"location"`
	}
	if err := c.callQuery(ctx, http.MethodPost, "/api/client/league/profile", nil, token, body, &reply); err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status >= 400 && api.Status < 500 {
			return nil, err
		}
		return nil, errors.Join(ErrLeagueGoalUnconfirmed, err)
	}
	want := "/profile?id=" + strconv.FormatInt(before.profile.Player.ID, 10) + "&mode=" + mode + "&tab=shelf#ziel"
	if reply.Location != want {
		return nil, errors.Join(ErrLeagueGoalUnconfirmed, c.protocol("unerwartete Zielbestätigung"))
	}
	after, err := c.readPersonal(ctx, token, account, mode)
	if err != nil {
		return nil, errors.Join(ErrLeagueGoalUnconfirmed, err)
	}
	if after.profile.Player.ID != before.profile.Player.ID || *after.profile.Private.Revision != revision+1 ||
		!slices.Equal(after.profile.Private.Goals, before.profile.Private.Goals) || after.selectedGoal() != key {
		return nil, ErrLeagueGoalUnconfirmed
	}
	return &after.view, nil
}
