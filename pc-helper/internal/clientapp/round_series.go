package clientapp

import (
	"context"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

type seriesAPI interface {
	RoundSeries(context.Context, string, string, string) (*portal.SeriesView, error)
}

type matchSeriesAPI interface {
	RoundSeriesForMatch(context.Context, string, portal.Match) (*portal.SeriesView, error)
}

type cupSeriesAPI interface {
	CupSeries(context.Context, string, portal.Match, string) (*portal.SeriesView, error)
}

// These are the authenticated Home facts that bind a series to the
// selected round. No role, result or opponent is supplied by the UI.
func seriesSource(m MatchView) portal.Match {
	return portal.Match{ID: m.ID, Game: m.Game, Mode: m.Mode, Room: m.Room, Server: m.Server,
		Host: m.Host, Opponent: m.Opponent, Role: m.Role, State: m.State, Tournament: m.Tournament, Winner: m.Winner}
}

func verifiedDecider(m MatchView, s *portal.SeriesView) bool {
	if s == nil || s.ID == m.ID || !matchIDPattern.MatchString(s.ID) || s.MatchID != m.ID ||
		s.Mode != m.Mode || s.State != "done" || s.BestOf != 3 || !s.Rated || s.Paused ||
		(s.Kind != "regular" && s.Kind != "rematch") || s.Draws < 0 ||
		m.State != "confirmed" || m.Tournament || m.Winner == nil {
		return false
	}
	return *m.Winner == "pc" && s.GuestWins == 2 && s.HostWins >= 0 && s.HostWins < 2 ||
		*m.Winner == "android" && s.HostWins == 2 && s.GuestWins >= 0 && s.GuestWins < 2
}

// Only a deliberate lookup of a previously verified round may query the
// league API. Never let this request reach the generic Community POST route.
func (c *Controller) roundSeries(q portal.CommunityRequest) CommunityReply {
	api, ok := c.portal.(seriesAPI)
	cupAPI, cupSupported := c.portal.(cupSeriesAPI)
	cup := q.Action == "cup-series"
	if cup {
		expected := portal.CommunityRequest{Action: q.Action, ID: q.ID, Ref: q.Ref, Mode: q.Mode, AccountRevision: q.AccountRevision}
		if !cupSupported || q != expected || !matchIDPattern.MatchString(q.Ref) || q.AccountRevision == 0 {
			return CommunityReply{Error: "Für diese Runde ist kein Serienstand verfügbar."}
		}
	} else if q != (portal.CommunityRequest{Action: "round-series", ID: q.ID, Mode: q.Mode, AccountRevision: q.AccountRevision}) {
		return CommunityReply{Error: "Für diese Runde ist kein Serienstand verfügbar."}
	}
	if !ok || !matchIDPattern.MatchString(q.ID) || (q.Mode != "bng" && q.Mode != "roper") {
		return CommunityReply{Error: "Für diese Runde ist kein Serienstand verfügbar."}
	}
	if !c.beginAction("Serienstand wird geprüft …") {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(text string) CommunityReply {
		c.finish("Serienstand nicht geladen.", text)
		return CommunityReply{Error: text}
	}
	stored, _, signedIn := c.session()
	if !signedIn {
		return fail("Melde dich zuerst an.")
	}
	verified := func() (uint64, MatchView, seriesRound, bool) {
		c.mu.RLock()
		defer c.mu.RUnlock()
		if c.current == nil || *c.current != stored || !c.verifiedMatches[q.ID] || c.pollPaused || c.sessionExpired {
			return 0, MatchView{}, seriesRound{}, false
		}
		var found MatchView
		for _, m := range c.matches {
			if m.ID == q.ID {
				if found.ID != "" || m.Mode != q.Mode {
					return 0, MatchView{}, seriesRound{}, false
				}
				found = m
			}
		}
		return c.accountRevision, found, c.seriesRounds[q.ID], found.ID != ""
	}
	revision, selected, link, own := verified()
	if !own {
		return fail("Aktualisiere deine Begegnungen, um diese Runde zu prüfen.")
	}
	if q.AccountRevision != 0 && (revision != q.AccountRevision || !c.activeAccountRevision(stored, revision)) {
		return fail("Die Anmeldung hat sich geändert.")
	}
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	if cup {
		source := seriesSource(selected)
		if !source.Tournament || stored.Player == "" || source.Self() != stored.Player ||
			revision != q.AccountRevision || !c.activeAccountRevision(stored, revision) {
			return fail("Die Anmeldung hat sich geändert.")
		}
		series, err := cupAPI.CupSeries(ctx, stored.Token, source, q.Ref)
		now, row, _, valid := verified()
		if !valid || now != revision || !c.activeAccountRevision(stored, revision) {
			return fail("Die Anmeldung hat sich geändert.")
		}
		if unauthorized(err) {
			return CommunityReply{Error: c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.").Error}
		}
		if err != nil {
			return fail(communityError(q.Action, err))
		}
		if !row.Tournament || row.Game != selected.Game || row.State != selected.State || row.Host != selected.Host ||
			row.Opponent != selected.Opponent || row.Role != selected.Role || row.Room != selected.Room || row.Server != selected.Server ||
			(row.Winner == nil) != (selected.Winner == nil) || row.Winner != nil && *row.Winner != *selected.Winner ||
			series != nil && (series.Kind != "cup" || series.Mode != q.Mode || series.MatchID != q.ID ||
				(series.State == "done") != (row.State == "confirmed")) {
			return fail("Die Runde hat sich geändert. Prüfe den Serienstand erneut.")
		}
		c.finish("Serienstand geprüft.", "")
		return CommunityReply{Data: portal.CommunityData{Action: q.Action, ID: q.ID, TournamentID: q.Ref, Series: series}}
	}
	// A fresh reading of this result supersedes its previous offer, even
	// if the new request fails or now reports a pause.
	for id, offer := range c.seriesHostOffers {
		if offer.previous != nil && offer.previous.before.MatchID == q.ID {
			delete(c.seriesHostOffers, id)
		}
	}
	var series *portal.SeriesView
	var err error
	resolver, supported := api.(matchSeriesAPI)
	resolve := supported && selected.State == "confirmed" && !selected.Tournament && selected.Winner != nil
	expected, intermediate := link.after(selected)
	// A friendly has no rated rematch that could prove its last round.
	// Query only the series ID authenticated while this round was open.
	friendlyEnd := !intermediate && selected.State == "confirmed" && link.before.Kind == "friendly"
	if friendlyEnd && (expected.State != "done" || expected.Rated) {
		return fail("Die Runde hat sich geändert. Prüfe den Serienstand erneut.")
	}
	if intermediate || friendlyEnd {
		series, err = api.RoundSeries(ctx, stored.Token, q.Mode, expected.ID)
	} else if resolve {
		series, err = resolver.RoundSeriesForMatch(ctx, stored.Token, seriesSource(selected))
	} else {
		series, err = api.RoundSeries(ctx, stored.Token, q.Mode, q.ID)
	}
	if unauthorized(err) {
		return CommunityReply{Error: c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.").Error}
	}
	if err != nil {
		return fail(communityError(q.Action, err))
	}
	current, latest, latestLink, valid := verified()
	if !valid || current != revision || ctx.Err() != nil || !c.activeAccountRevision(stored, revision) {
		return fail("Die Anmeldung hat sich geändert.")
	}
	data := portal.CommunityData{Action: q.Action, ID: q.ID, Series: series}
	if intermediate {
		if latestLink != link || !link.follows(selected, series) || !link.follows(latest, series) {
			return fail("Die Runde hat sich geändert. Prüfe den Serienstand erneut.")
		}
		data.PreviousRound = true
	} else if friendlyEnd {
		after, _ := latestLink.after(latest)
		if latestLink != link || after != expected || series == nil || *series != expected {
			return fail("Die Runde hat sich geändert. Prüfe den Serienstand erneut.")
		}
	} else if series != nil && series.State == "done" && series.ID != q.ID {
		if !resolve || !verifiedDecider(selected, series) || !verifiedDecider(latest, series) ||
			selected.Game != latest.Game || selected.Host != latest.Host || selected.Opponent != latest.Opponent ||
			selected.Role != latest.Role || selected.Room != latest.Room || selected.Server != latest.Server {
			return fail("Aktualisiere deine Begegnungen, um diese Runde zu prüfen.")
		}
		data.LastRoundRematch = true
	}
	if series != nil && (intermediate || series.ID == q.ID || series.MatchID == q.ID) &&
		c.rememberSeriesRound(revision, latest, series) {
		return fail("Die Runde hat sich geändert. Prüfe den Serienstand erneut.")
	}
	// Unversioned requests remain read-only for existing result views.
	if q.AccountRevision != 0 && series != nil && selected.State == "confirmed" && latestLink == link {
		data.NextRoundReady = c.offerContinuation(stored.Player, revision, selected, link, *series)
	}
	if series == nil {
		m, exists := c.ownMatch(q.ID)
		data.CanCancelPaired = exists && m.Role == portal.RoleGuest && m.State == portal.StatePaired &&
			hasAction(m.Actions, "cancel") && c.interruptIdle(ctx, q.ID) && c.interruptCard(q.ID, q.Mode, nil, false)
	}
	c.finish("Serienstand geprüft.", "")
	return CommunityReply{Data: data}
}
