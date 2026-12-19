package clientapp

import (
	"context"
	"errors"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

type leagueGuestWriter interface {
	LeagueGuest(ctx context.Context, token, account, name, mode, ref, caption string, page int, rivals bool) (*portal.LeagueProfile, error)
}

type leagueGuestManager interface {
	ChangeLeagueGuest(ctx context.Context, token, account, name, mode, action, ref, caption string, page int, rivals bool) (*portal.LeagueProfile, error)
}

// Guest entries are public and have no offline queue. Never include the
// recipient, caption or selection in a snapshot, even on ambiguous failure.
func (c *Controller) writeLeagueGuest(r portal.CommunityRequest) CommunityReply {
	api, canWrite := c.portal.(leagueGuestWriter)
	manager, canManage := c.portal.(leagueGuestManager)
	create, remove := r.Action == "league-guest", r.Action == "league-guest-delete"
	want := portal.CommunityRequest{Action: r.Action, AccountRevision: r.AccountRevision,
		Mode: r.Mode, Name: r.Name, Page: r.Page, Rivals: r.Rivals, Ref: r.Ref, Text: r.Text}
	const changed = "Das Gästebuch hat sich geändert. Lade es erneut."
	const uncertain = "Dein Eintrag ist nicht bestätigt. Prüfe zuerst das Gästebuch."
	if create && !canWrite || !create && !canManage || r != want || r.AccountRevision == 0 || r.Mode != "bng" && r.Mode != "roper" ||
		!inviteName.MatchString(r.Name) || r.Page < 0 || r.Page > 1000000 || !portal.ValidGuestRef(r.Ref) {
		return CommunityReply{Error: changed}
	}
	if remove {
		if r.Text != "" {
			return CommunityReply{Error: changed}
		}
	} else {
		caption, valid := portal.GuestCaption(r.Text)
		if !valid {
			return CommunityReply{Error: "Prüfe Text und Zeichenlänge."}
		}
		r.Text = caption
	}
	status := "Gruß wird eingetragen …"
	if !create {
		status = "Gästebuch wird aktualisiert …"
	}
	if !c.beginAction(status) {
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
	if strings.EqualFold(stored.Player, r.Name) && (!remove || stored.Player != r.Name || r.Rivals) {
		return fail("Das Gästebuch ist geschlossen.")
	}
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	defer cancel()
	var p *portal.LeagueProfile
	var err error
	message := "Dein Gruß steht im Gästebuch."
	if create {
		p, err = api.LeagueGuest(ctx, stored.Token, stored.Player, r.Name, r.Mode, r.Ref, r.Text, r.Page, r.Rivals)
	} else {
		action := "editPost"
		message = "Dein Gruß wurde geändert."
		if remove {
			action, message = "delete", "Der Gruß wurde gelöscht."
		}
		p, err = manager.ChangeLeagueGuest(ctx, stored.Token, stored.Player, r.Name, r.Mode, action, r.Ref, r.Text, r.Page, r.Rivals)
	}
	switch {
	case !active():
		return fail(uncertain)
	case unauthorized(err):
		s := c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.")
		return CommunityReply{Error: s.Error}
	case errors.Is(err, portal.ErrLeagueGuestUnconfirmed):
		return fail(uncertain)
	case errors.Is(err, portal.ErrLeagueGuestChanged):
		return fail(changed)
	case err != nil:
		return fail(communityError(r.Action, err))
	case ctx.Err() != nil || !confirmedGuest(p, r, stored.Player):
		return fail(uncertain)
	}
	c.finish(message, "")
	return CommunityReply{Message: message, Data: portal.CommunityData{
		Version: 1, Action: r.Action, LeagueProfile: p,
	}}
}

func confirmedGuest(p *portal.LeagueProfile, r portal.CommunityRequest, author string) bool {
	if p == nil || p.Name != r.Name || p.Mode != r.Mode || p.History.Page != r.Page ||
		p.Rivals != r.Rivals || p.Rivals && p.Comparison == nil || p.Guestbook == nil {
		return false
	}
	book := p.Guestbook
	owner := r.Name == author
	if len(book.Entries) > 100 || (len(book.Entries) == 100 || owner) && book.Ref != "" ||
		len(book.Entries) < 100 && !owner && (!portal.ValidGuestRef(book.Ref) || book.Ref == r.Ref) {
		return false
	}
	confirmed := r.Action == "league-guest-delete"
	for _, entry := range book.Entries {
		if entry.DeleteRef == r.Ref || entry.EditRef == r.Ref {
			return false
		}
		if entry.Name == author && entry.Caption == r.Text && (r.Action == "league-guest" ||
			portal.ValidGuestRef(entry.EditRef) && portal.ValidGuestRef(entry.DeleteRef)) {
			confirmed = true
		}
	}
	return confirmed
}
