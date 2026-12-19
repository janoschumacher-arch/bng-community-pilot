package clientapp

import (
	"context"
	"errors"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

type leagueDesigner interface {
	LeagueEditor(ctx context.Context, token, account, mode string) (*portal.LeagueEditor, error)
	SaveLeagueDesign(ctx context.Context, token, account, mode, ref string, design portal.LeagueDesign) (*portal.LeagueEditor, error)
}

// Editor data can contain the hidden biography. Only the initiating command
// gets that projection. It never becomes part of a snapshot or offline job.
func (c *Controller) designLeagueProfile(r portal.CommunityRequest) CommunityReply {
	api, ok := c.portal.(leagueDesigner)
	const changed = "Das Ligaprofil hat sich geändert. Lade es erneut."
	const uncertain = "Speichern nicht bestätigt. Prüfe dein Profil vor einer weiteren Änderung."
	save := r.Action == "league-save"
	want := portal.CommunityRequest{Action: r.Action, Mode: r.Mode, AccountRevision: r.AccountRevision}
	var design portal.LeagueDesign
	if save {
		want.Design, want.Ref = r.Design, r.Ref
		if r.Design == nil || !portal.ValidDesignRef(r.Ref) {
			return CommunityReply{Error: changed}
		}
		var valid bool
		design, valid = portal.NormalizeLeagueDesign(*r.Design)
		if !valid {
			return CommunityReply{Error: "Prüfe Texte, Farben und Profilbereiche."}
		}
	}
	if !ok || r != want || r.AccountRevision == 0 || r.Mode != "bng" && r.Mode != "roper" {
		return CommunityReply{Error: "Diese Ligaansicht ist nicht verfügbar."}
	}
	label := "Ligastand wird geladen …"
	if save {
		label = "Ligaprofil wird gespeichert …"
	}
	if !c.beginAction(label) {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(message string) CommunityReply {
		c.finish("Portalaktion nicht ausgeführt.", message)
		return CommunityReply{Error: message}
	}
	stored, _, signedIn := c.session()
	active := func() bool { return c.activeAccountRevision(stored, r.AccountRevision) }
	if !signedIn || stored.Player == "" || !active() {
		return fail("Die Anmeldung hat sich geändert.")
	}
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	defer cancel()
	var view *portal.LeagueEditor
	var err error
	if save {
		view, err = api.SaveLeagueDesign(ctx, stored.Token, stored.Player, r.Mode, r.Ref, design)
	} else {
		view, err = api.LeagueEditor(ctx, stored.Token, stored.Player, r.Mode)
	}
	switch {
	case !active():
		return fail("Die Anmeldung hat sich geändert.")
	case unauthorized(err):
		s := c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.")
		return CommunityReply{Error: s.Error}
	case errors.Is(err, portal.ErrLeagueDesignUnconfirmed):
		return fail(uncertain)
	case errors.Is(err, portal.ErrLeagueDesignChanged):
		return fail(changed)
	case err != nil:
		return fail(communityError(r.Action, err))
	}
	message := ""
	if ctx.Err() != nil || view == nil || view.Name != stored.Player || view.Mode != r.Mode ||
		!portal.ValidDesignRef(view.Ref) || view.Pins == nil || len(view.Pins) > 3 || !canonicalDesign(view.Design) {
		if save {
			return fail(uncertain)
		}
		return fail(changed)
	}
	if save {
		// Omitted pin selection means preserve. The portal client has
		// already verified the keys against the authenticated snapshot.
		if design.Pins == nil {
			design.Pins = view.Design.Pins
		}
		if view.Ref == r.Ref || !view.Design.Equal(design) {
			return fail(uncertain)
		}
		message = "Dein Ligaprofil ist gespeichert."
	}
	c.finish("Ligastand aktualisiert.", "")
	return CommunityReply{Message: message, Data: portal.CommunityData{
		Version: 1, Action: r.Action, LeagueEditor: view,
	}}
}

func canonicalDesign(d portal.LeagueDesign) bool {
	clean, valid := portal.NormalizeLeagueDesign(d)
	return valid && d.Equal(clean)
}
