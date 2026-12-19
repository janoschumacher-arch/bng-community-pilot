package portal

import (
	"context"
	"crypto/hmac"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

var (
	ErrLeagueHonorChanged     = errors.New("Die Auswahl für diese Ehrung ist nicht mehr aktuell. Öffne das Liga-Profil erneut.")
	ErrLeagueHonorUnconfirmed = errors.New("Für diesen Vorschlag fehlt die Bestätigung. Er kann bereits zur Prüfung vorliegen.")
)

// Only the category and session-bound choice reach the desktop. The numeric
// target of a nomination must come from a freshly resolved visitor profile.
type LeagueHonorChoice struct {
	Kind   string `json:"kind"`
	Ref    string `json:"ref"`
	target int64
}

func (p *LeagueProfile) honorChoices(token, account string, viewer, target int64) []LeagueHonorChoice {
	// Earlier portals have no collection. The profile action accepts at
	// most fifteen digits for a player number.
	if p.Shelf == nil || viewer <= 0 || target <= 0 || target >= 1e15 || viewer == target || strings.EqualFold(account, p.Name) {
		return nil
	}
	granted := make(map[string]bool)
	for _, item := range p.Shelf.Items {
		if item.Family == "honor" {
			granted[item.Kind] = true
		}
	}
	var choices []LeagueHonorChoice
	for _, kind := range [...]string{"writer", "host", "pioneer"} {
		if granted[kind] {
			continue
		}
		ref := designRef(token, "bngpilot/league-nominate/v1", viewer, account, target, p.Name, p.Mode, p.History.Page, p.Rivals, kind)
		if ref != "" {
			choices = append(choices, LeagueHonorChoice{Kind: kind, Ref: ref, target: target})
		}
	}
	return choices
}

// Require the exact normalized text that the player reviewed. The desktop
// cannot submit a numeric target or supply the category independently.
func ValidLeagueHonorRequest(r CommunityRequest) bool {
	want := CommunityRequest{Action: "league-nominate", AccountRevision: r.AccountRevision, Mode: r.Mode,
		Name: r.Name, Page: r.Page, Rivals: r.Rivals, Ref: r.Ref, Text: r.Text}
	return r == want && r.AccountRevision != 0 && (r.Mode == "bng" || r.Mode == "roper") &&
		profileName(r.Name) && r.Page >= 0 && r.Page <= 1000000 && gameRef.MatchString(r.Ref) && shelfText(r.Text, 300)
}

// NominateLeagueHonor submits a proposal for independent review. Pending
// proposals are deliberately absent from the public collection. Do not
// infer approval, read back private records or retry an uncertain write.
func (c *Client) NominateLeagueHonor(ctx context.Context, token, account string, r CommunityRequest) error {
	if !ValidLeagueHonorRequest(r) || strings.EqualFold(account, r.Name) {
		return c.protocol("ungültiger Vorschlag für eine Ehrung")
	}
	profile, err := c.leagueProfile(ctx, token, account, r.Name, r.Mode, r.Page, r.Rivals, nil)
	if err != nil {
		return err
	}
	for _, choice := range profile.HonorChoices {
		if !hmac.Equal([]byte(choice.Ref), []byte(r.Ref)) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		target := strconv.FormatInt(choice.target, 10)
		body := map[string]string{"action": "nominate", "mode": r.Mode, "target": target, "kind": choice.Kind, "reason": r.Text}
		var reply map[string]string
		if err := c.call(ctx, http.MethodPost, editorPath, token, body, &reply); err != nil {
			// Never include server or transport text that could echo the reason.
			var api *APIError
			if errors.As(err, &api) && api.Status >= 400 && api.Status < 500 {
				return &APIError{Status: api.Status, RetryAfter: api.RetryAfter}
			}
			return ErrLeagueHonorUnconfirmed
		}
		if len(reply) != 1 || reply["location"] != "/profile?id="+target+"&mode="+r.Mode+"&tab=shelf&nominated=1#trophys" {
			return ErrLeagueHonorUnconfirmed
		}
		return nil
	}
	return ErrLeagueHonorChanged
}
