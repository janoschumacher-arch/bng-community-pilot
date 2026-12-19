package clientapp

import (
	"context"
	"errors"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

type leagueHonorWriter interface {
	NominateLeagueHonor(context.Context, string, string, portal.CommunityRequest) error
}

// The reason may become public only after independent review. Do not put
// it in a snapshot or queue, including after a missing acknowledgement.
func (c *Controller) nominateLeagueHonor(r portal.CommunityRequest) CommunityReply {
	const invalid = "Prüfe die Ehrung und die Begründung."
	const changed = "Diese Auswahl ist nicht mehr aktuell. Öffne das Profil erneut."
	const uncertain = "Die Übertragung ist unklar. Der Vorschlag kann bereits zur Prüfung vorliegen."
	const accepted = "Dein Vorschlag liegt zur Prüfung vor."

	api, ok := c.portal.(leagueHonorWriter)
	if !ok || !portal.ValidLeagueHonorRequest(r) {
		return CommunityReply{Error: invalid}
	}
	if !c.beginAction("Vorschlag wird gesendet …") {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(message string) CommunityReply {
		c.finish("Änderung nicht bestätigt.", message)
		return CommunityReply{Error: message}
	}
	stored, _, signedIn := c.session()
	active := func() bool { return c.activeAccountRevision(stored, r.AccountRevision) }
	if !signedIn || stored.Player == "" || !active() {
		return fail("Die Anmeldung hat sich geändert.")
	}
	if strings.EqualFold(r.Name, stored.Player) {
		return fail(changed)
	}
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	defer cancel()
	err := api.NominateLeagueHonor(ctx, stored.Token, stored.Player, r)
	var response *portal.APIError
	switch {
	case !active():
		return fail(uncertain)
	case unauthorized(err):
		s := c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.")
		return CommunityReply{Error: s.Error}
	case errors.Is(err, portal.ErrLeagueHonorUnconfirmed), ctx.Err() != nil:
		return fail(uncertain)
	case errors.Is(err, portal.ErrLeagueHonorChanged):
		return fail(changed)
	case errors.As(err, &response) && response.Status >= 400 && response.Status < 500:
		switch response.Status {
		case 409:
			return fail("Diese Ehrung besteht bereits oder liegt zur Prüfung vor.")
		case 429:
			return fail("Bitte warte mit weiteren Vorschlägen. Pro Tag sind höchstens drei möglich.")
		case 400:
			return fail(invalid)
		default:
			return fail(communityError(r.Action, err))
		}
	case err != nil:
		return fail(uncertain)
	}
	c.finish(accepted, "")
	return CommunityReply{Message: accepted, Data: portal.CommunityData{Version: 1, Action: r.Action}}
}
