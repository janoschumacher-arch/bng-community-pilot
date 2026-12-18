package clientapp

import (
	"testing"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/session"
)

func TestSeriesRoundNeedsAnAuthenticatedLink(t *testing.T) {
	const first = "00000000-0000-4000-8000-000000000001"
	const second = "00000000-0000-4000-8000-000000000002"
	const third = "00000000-0000-4000-8000-000000000003"
	old := portal.SeriesView{Mode: "bng", Kind: "regular", State: "open", ID: first, MatchID: second, BestOf: 3, Rated: true, GuestWins: 1}
	win := "android"
	a := MatchView{ID: first, Game: "BnG A123456789", State: "confirmed", Mode: "bng", Host: "Paul", Opponent: "Nora", Role: "host", Room: "Cups1", Server: "FRAG_NET"}
	b := a
	b.ID, b.Game, b.State = second, "BnG B123456789", "reserved"
	end := b
	end.State, end.Winner = "confirmed", &win
	newController := func() *Controller {
		c := &Controller{current: &session.Session{Player: "Paul"}, accountRevision: 1, matches: []MatchView{a, b}}
		c.recordMatchesLocked(c.matches)
		c.rememberSeriesRound(1, a, &old)
		return c
	}
	c := newController()
	c.recordMatchesLocked([]MatchView{end, a})
	link := c.seriesRounds[second]
	now := old
	now.HostWins, now.MatchID = 1, third
	if !link.follows(end, &now) {
		t.Fatal("1:1 must retain the exact relation through a Home refresh")
	}
	t.Run("conflicting series", func(t *testing.T) {
		c := newController()
		if c.rememberSeriesRound(1, b, &old) {
			t.Fatal("an identical lookup must stay available")
		}
		other := old
		other.ID = third
		if !c.rememberSeriesRound(1, b, &other) || !c.rememberSeriesRound(1, b, &old) {
			t.Fatal("a conflicting association must not be resolved by response order")
		}
		c.recordMatchesLocked([]MatchView{end, a})
		if _, ok := c.seriesRounds[second].after(end); ok {
			t.Fatal("conflicting series used for a follow-up")
		}
	})
	for _, bad := range []func(*portal.SeriesView){
		func(s *portal.SeriesView) { s.ID = third },
		func(s *portal.SeriesView) { s.MatchID = second },
		func(s *portal.SeriesView) { s.MatchID = first },
		func(s *portal.SeriesView) { s.Mode = "roper" },
		func(s *portal.SeriesView) { s.Kind = "rematch" },
		func(s *portal.SeriesView) { s.Rated = false },
		func(s *portal.SeriesView) { s.State = "done" },
		func(s *portal.SeriesView) { s.Draws = 1 },
		func(s *portal.SeriesView) { s.HostWins = 0 },
	} {
		other := now
		bad(&other)
		if link.follows(end, &other) {
			t.Fatalf("unproven transition accepted: %+v", other)
		}
	}
	win = "pc"
	if _, ok := link.after(end); ok {
		t.Fatal("a deciding win must use the last-round resolver")
	}
	win = "draw"
	draw := old
	draw.MatchID, draw.Draws = third, 1
	if !link.follows(end, &draw) {
		t.Fatal("an extra drawn round must remain part of this series")
	}
	for name, change := range map[string]func(*Controller){
		"logout":         func(c *Controller) { c.clearHomeLocked() },
		"expired":        func(c *Controller) { c.verifiedMatches = nil; c.recordMatchesLocked(c.matches) },
		"missing":        func(c *Controller) { c.recordMatchesLocked([]MatchView{a}) },
		"duplicate":      func(c *Controller) { c.recordMatchesLocked([]MatchView{a, b, b}) },
		"other player":   func(c *Controller) { m := b; m.Opponent = "Jane"; c.recordMatchesLocked([]MatchView{a, m}) },
		"different game": func(c *Controller) { m := b; m.Game = "BnG C123456789"; c.recordMatchesLocked([]MatchView{a, m}) },
	} {
		t.Run(name, func(t *testing.T) {
			c := newController()
			change(c)
			if len(c.seriesRounds) != 0 {
				t.Fatal("stale round link survived")
			}
		})
	}
}
