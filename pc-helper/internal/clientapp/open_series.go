package clientapp

import (
	"context"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

type openCupSeriesAPI interface {
	OpenRoundSeriesWithCups(context.Context, string, string) ([]portal.SeriesView, []portal.CupSeriesView, error)
}

// Never turn a cup row into an offer to claim an ordinary series.
func (c *Controller) openSeriesCard(account, mode string, s portal.SeriesView) (MatchView, bool) {
	return c.activeSeriesCard(account, mode, s, "")
}

// The league identifies the current round even after the first round
// leaves Home. Join only on that UUID, never on opponents or scores.
func (c *Controller) activeSeriesCard(account, mode string, s portal.SeriesView, cupID string) (MatchView, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var current, first *MatchView
	for i := range c.matches {
		m := &c.matches[i]
		if cupID != "" && m.ID == cupID {
			return MatchView{}, false
		}
		switch m.ID {
		case s.MatchID:
			if current != nil || !c.verifiedMatches[m.ID] {
				return MatchView{}, false
			}
			current = m
		case s.ID:
			if first != nil || !c.verifiedMatches[m.ID] {
				return MatchView{}, false
			}
			first = m
		}
	}
	if current == nil {
		return MatchView{}, false
	}
	m := *current
	if first != nil && (first.Tournament != m.Tournament || first.Mode != m.Mode || first.Host != m.Host ||
		first.Opponent != m.Opponent || first.Role != m.Role || first.Server != m.Server || first.Room != m.Room) {
		return MatchView{}, false
	}
	if _, linked := c.seriesRounds[m.ID]; linked && (s.ID == m.ID || cupID != "") {
		return MatchView{}, false
	}
	card := portal.TitleMatch{ID: m.ID, Mode: m.Mode, Game: m.Game, State: m.State, Role: m.Role,
		Host: m.Host, Opponent: m.Opponent, Server: m.Server, Room: m.Room, AppPaired: m.AppPaired, Tournament: m.Tournament}
	if cupID != "" {
		// A resumed series can have a cancelled first game, but never
		// two current reservations. A draw still advances the round ID.
		if first != nil && (first.Game == "" || first.State != "confirmed" && first.State != "cancelled" && first.State != "expired") {
			return MatchView{}, false
		}
		until, err := time.Parse(time.RFC3339Nano, m.Expires)
		cup := portal.CupSeriesView{SeriesView: s, TournamentID: cupID}
		return m, err == nil && until.After(time.Now()) && cup.ActiveBestOfThree(account, mode, card)
	}
	return m, s.ActiveBestOfThree(account, mode, card)
}

// Reject ambiguous links before recording an offer or a round association.
// A player has at most one active pairing in a single elimination bracket.
func distinctOpenSeries(list []portal.SeriesView, cups []portal.CupSeriesView) bool {
	seen := make(map[string]bool)
	add := func(s portal.SeriesView) bool {
		if seen[s.ID] || seen[s.MatchID] {
			return false
		}
		seen[s.ID], seen[s.MatchID] = true, true
		return true
	}
	for _, s := range list {
		if !add(s) {
			return false
		}
	}
	for _, cup := range cups {
		if !add(cup.SeriesView) || seen[cup.TournamentID] || cup.TournamentID == "" || cup.Kind != "cup" {
			return false
		}
		seen[cup.TournamentID] = true
	}
	return true
}

// One explicit, personal GET. Do not refresh Home, reserve another round
// or ask for every game's details. Old pilots return nil instead of a list.
func (c *Controller) openSeries(q portal.CommunityRequest) CommunityReply {
	const unavailable = "Dieses Portal bietet keine Ligaansicht an."
	const changed = "Die Anmeldung hat sich geändert."
	want := portal.CommunityRequest{Action: "open-series", Mode: q.Mode, AccountRevision: q.AccountRevision}
	if q != want || q.AccountRevision == 0 || q.Mode != "bng" && q.Mode != "roper" {
		return CommunityReply{Error: portal.ErrResumeChanged.Error()}
	}
	api, ok := c.portal.(openSeriesAPI)
	if !ok {
		return CommunityReply{Error: unavailable}
	}
	if !c.beginAction("Serienstand wird geprüft …") {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(message string) CommunityReply {
		c.finish("Serienstand nicht geladen.", message)
		return CommunityReply{Error: message}
	}
	stored, _, signedIn := c.session()
	active := func() bool {
		c.mu.RLock()
		defer c.mu.RUnlock()
		return c.current != nil && *c.current == stored && c.accountRevision == q.AccountRevision &&
			c.verifiedMatches != nil && !c.sessionExpired && !c.pollPaused && c.ctx.Err() == nil
	}
	if !signedIn || stored.Player == "" || !active() {
		return fail(changed)
	}
	c.seriesHostOffers = nil
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	var list []portal.SeriesView
	var cups []portal.CupSeriesView
	var err error
	if combined, supported := api.(openCupSeriesAPI); supported {
		list, cups, err = combined.OpenRoundSeriesWithCups(ctx, stored.Token, q.Mode)
	} else {
		list, err = api.OpenRoundSeries(ctx, stored.Token, q.Mode)
	}
	if !active() {
		return fail(changed)
	}
	if unauthorized(err) {
		return CommunityReply{Error: c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.").Error}
	}
	if err != nil {
		return fail(communityError(q.Action, err))
	}
	if ctx.Err() != nil {
		return fail(communityError(q.Action, ctx.Err()))
	}
	if list == nil && cups == nil {
		return fail(unavailable)
	}
	if !distinctOpenSeries(list, cups) {
		return fail(portal.ErrResumeChanged.Error())
	}
	data := portal.CommunityData{Action: q.Action}
	for _, s := range list {
		m, ok := c.openSeriesCard(stored.Player, q.Mode, s)
		if ok && !c.rememberSeriesRound(q.AccountRevision, m, &s) {
			data.OpenSeries = append(data.OpenSeries, s)
			c.offerSeriesHost(q.AccountRevision, s, m, nil)
		}
	}
	for _, cup := range cups {
		if _, ok := c.activeSeriesCard(stored.Player, q.Mode, cup.SeriesView, cup.TournamentID); ok {
			data.OpenCupSeries = append(data.OpenCupSeries, cup)
		}
	}
	if !active() {
		return fail(changed)
	}
	c.finish("Serienstand geprüft.", "")
	return CommunityReply{Data: data}
}
