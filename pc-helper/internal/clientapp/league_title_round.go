package clientapp

import (
	"context"
	"errors"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

type titleRoundAPI interface {
	PrepareTitleSeries(ctx context.Context, token, account, mode, ref string) (*portal.TitleSetup, error)
	TitleSeries(ctx context.Context, token, account, mode, action, ref, server, room string) (*portal.TitleRound, error)
}

type titleRoundChoice struct {
	qualifier bool
	selected  int64
	opponent  string // only after a verified preview
}

func offerTitleRound(t *portal.LeaguePersonalTitle, choices map[string]titleOffer, revision uint64) {
	a := t.Appointment
	prepare, open := a.PrepareRef, a.OpenRef
	a.PrepareRef, a.OpenRef = "", ""
	if t.Phase != "assigned" || !t.Participant || t.CanApply || t.UnderReview || t.DefensePaused ||
		t.VacationUntil != 0 || t.Alternate || t.Qualifying || a.Mediation || a.Selected <= 0 ||
		a.Selected < a.When || a.Selected >= a.Deadline || a.Ready == a.Series ||
		(a.Ready && open != "") || (a.Series && prepare != "") {
		return
	}
	item := titleOffer{revision: revision, round: &titleRoundChoice{qualifier: a.Qualifier, selected: a.Selected}}
	if a.Ready {
		item.action, item.key = "league-title-prepare", prepare
		a.PrepareRef = item.issue(choices)
	} else {
		item.action, item.key = "league-title-open", open
		a.OpenRef = item.issue(choices)
	}
}

func validTitleOpponent(account, name string) bool {
	return inviteName.MatchString(name) && strings.Trim(name, ".") != "" && !strings.EqualFold(account, name)
}

// An invitation and a round share an ID only at the start of the series.
// Never search by opponent or score. The current round must also be unique
// in Home and belong to this session under the exact assigned roles.
func (c *Controller) titleMatch(account string, q portal.CommunityRequest, choice *titleRoundChoice, result *portal.TitleRound) *portal.TitleMatch {
	if result == nil || !validTitleOpponent(account, result.Opponent) {
		return nil
	}
	s := result.Series
	kind := "title"
	if choice.qualifier {
		kind = "qualifier"
	}
	if s.Mode != q.Mode || !matchIDPattern.MatchString(s.ID) || !matchIDPattern.MatchString(s.MatchID) ||
		s.State != "open" || s.Kind != kind || s.BestOf != 3 || !s.Rated || s.Paused || s.Draws < 0 ||
		s.ID == s.MatchID && (s.HostWins != 0 || s.GuestWins != 0 || s.Draws != 0) ||
		s.HostWins < 0 || s.HostWins > 1 || s.GuestWins < 0 || s.GuestWins > 1 {
		return nil
	}
	creating := q.Action == "league-title-create"
	if creating && (s.ID != s.MatchID || s.HostWins != 0 || s.GuestWins != 0 || s.Draws != 0 ||
		result.Role != portal.RoleGuest || result.Opponent != choice.opponent) {
		return nil
	}
	host, guest := result.Opponent, account
	if result.Role == portal.RoleHost {
		host, guest = account, result.Opponent
	} else if result.Role != portal.RoleGuest {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.current == nil || c.current.Player != account || c.accountRevision != q.AccountRevision ||
		c.sessionExpired || c.pollPaused || !c.verifiedMatches[s.MatchID] {
		return nil
	}
	var found *portal.TitleMatch
	for _, m := range c.matches {
		if m.ID != s.MatchID {
			continue
		}
		addr, err := validSeekRequest(m.Mode, m.Server, m.Room)
		if found != nil || err != nil || addr.Room != m.Room || !inviteRoom.MatchString(m.Room) ||
			m.Mode != s.Mode || m.Role != result.Role || m.Host != host || m.Opponent != guest || m.Tournament || !inviteRoom.MatchString(m.Game) || strings.TrimSpace(m.Game) != m.Game ||
			(m.State != "reserved" && m.State != portal.StatePaired && m.State != portal.StateReported) ||
			creating && (m.Server != q.Server || m.Room != q.Room) {
			return nil
		}
		found = &portal.TitleMatch{ID: m.ID, Game: m.Game, Mode: m.Mode, State: m.State, Role: m.Role,
			Host: m.Host, Opponent: m.Opponent, Room: m.Room, Server: m.Server, AppPaired: m.AppPaired}
	}
	return found
}

func (c *Controller) titleRound(q portal.CommunityRequest) CommunityReply {
	const changed = "Diese Titelrunde ist nicht mehr aktuell. Lade den Stand in „Meine Liga“ neu."
	const uncertain = "Die Titelrunde ist nicht bestätigt. Lade den Stand in „Meine Liga“ neu und prüfe die laufende Serie."
	const expired = "Die Portalsitzung ist abgelaufen. Melde dich erneut an und prüfe deine Titelrunde."
	api, ok := c.portal.(titleRoundAPI)
	want := portal.CommunityRequest{Action: q.Action, Mode: q.Mode, AccountRevision: q.AccountRevision, Ref: q.Ref}
	creating := q.Action == "league-title-create"
	if creating {
		addr, err := validSeekRequest(q.Mode, q.Server, q.Room)
		if err != nil || addr.Room != q.Room || !inviteRoom.MatchString(q.Room) {
			return CommunityReply{Error: "Prüfe Server und Raum der Titelpartie."}
		}
		want.Server, want.Room = q.Server, q.Room
	}
	if !ok || want != q || q.AccountRevision == 0 || (q.Mode != "bng" && q.Mode != "roper") || !portal.ValidTitleRef(q.Ref) {
		return CommunityReply{Error: changed}
	}
	if !c.beginAction("Titelrunde wird geprüft …") {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(msg string) CommunityReply {
		c.finish("Titelrunde nicht bestätigt.", msg)
		return CommunityReply{Error: msg}
	}
	stored, restored, signedIn := c.session()
	active := func() bool { return c.activeAccountRevision(stored, q.AccountRevision) }
	if !signedIn || stored.Player == "" || !active() {
		return fail(changed)
	}
	item, ok := c.takeTitleChoice(q)
	if !ok || item.round == nil {
		return fail(changed)
	}
	ctx, cancel := context.WithTimeout(c.ctx, 25*time.Second)
	defer cancel()
	failed := func(err error) CommunityReply {
		if !active() {
			return fail(uncertain)
		}
		if unauthorized(err) {
			return CommunityReply{Error: c.finishExpired(expired).Error}
		}
		if errors.Is(err, portal.ErrLeagueTitleChanged) {
			return fail(changed)
		}
		if creating || errors.Is(err, portal.ErrLeagueTitleUnconfirmed) {
			return fail(uncertain)
		}
		return fail(communityError(q.Action, err))
	}
	data := portal.CommunityData{Version: 1, Action: q.Action}
	if q.Action == "league-title-prepare" {
		setup, err := api.PrepareTitleSeries(ctx, stored.Token, stored.Player, q.Mode, item.key)
		if err != nil {
			return failed(err)
		}
		if ctx.Err() != nil || !active() || setup == nil || setup.Mode != q.Mode || !validTitleOpponent(stored.Player, setup.Opponent) ||
			setup.Qualifier != item.round.qualifier || setup.Selected != item.round.selected ||
			!portal.ValidTitleRef(setup.Ref) || setup.Ref == item.key {
			return fail(changed)
		}
		preview := *setup
		item.action, item.key, item.round.opponent = "league-title-create", setup.Ref, setup.Opponent
		choices := make(map[string]titleOffer)
		preview.Ref = item.issue(choices)
		if preview.Ref == "" {
			return fail(changed)
		}
		c.titleOffers[q.Mode] = choices
		data.TitleSetup = &preview
		c.finish("Titelpartie vorbereitet.", "")
		return CommunityReply{Data: data}
	}
	action := "open"
	if creating {
		action = "create"
	}
	result, err := api.TitleSeries(ctx, stored.Token, stored.Player, q.Mode, action, item.key, q.Server, q.Room)
	if err != nil {
		return failed(err)
	}
	if result == nil || ctx.Err() != nil || !active() {
		return fail(uncertain)
	}
	if _, err = c.accountHome(stored, restored); err != nil {
		return failed(err)
	}
	if !active() || ctx.Err() != nil {
		return fail(uncertain)
	}
	card := c.titleMatch(stored.Player, q, item.round, result)
	if card == nil {
		return fail(uncertain)
	}
	data.TitleMatch, data.Series = card, &result.Series
	msg := "Aktuelle Titelrunde geprüft."
	if creating {
		msg = "Titelpartie angelegt."
	}
	c.finish(msg, "")
	return CommunityReply{Data: data, Message: msg}
}
