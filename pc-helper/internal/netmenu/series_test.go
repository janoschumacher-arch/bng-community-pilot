package netmenu

import (
	"bngpilot/pc-helper/internal/pregame"
	"bngpilot/pc-helper/internal/w2file"
	"slices"
	"testing"
)

func freeDuel() Result {
	r := Result{Host: "A", Guest: "B", Hosting: true, Winner: "B", Seconds: 11, room: "Practice", LobbyServer: "FRAG_NET"}
	r.rememberTeams(pregame.Snapshot{HostTeam: "Amber", GuestTeam: "Blue", Map: "Cups1", Profile: "BnG"})
	return r
}
func TestSeriesSwapAndDrawPreservePreviousSnapshots(t *testing.T) {
	r := freeDuel()
	var start *FreeSeries
	first := start.record(r)
	if first.First != "A" || first.WinsSecond != 1 || first.Played != 1 || r.opponent() != "B" {
		t.Fatal(first)
	}
	r.Host, r.Guest, r.Hosting = "B", "A", false
	r.hostTeams, r.guestTeams = []string{"Blue"}, []string{"Amber"}
	r.Winner = "A"
	second := first.record(r)
	if second.Played != 2 || second.WinsFirst != 1 || second.WinsSecond != 1 || second.Rounds[1].Host != "B" || r.opponent() != "B" {
		t.Fatal(second)
	}
	r.Draw, r.Winner = true, "Unentschieden"
	third := second.record(r)
	if third.Played != 3 || third.Draws != 1 || !third.Rounds[2].Draw || first.Played != 1 || len(first.Rounds) != 1 {
		t.Fatal(third, first)
	}
	r.Reason = "abgebrochen"
	if third.record(r) != third {
		t.Fatal("counted an aborted round")
	}
	r.Reason = ""
	for i := 0; i < 40; i++ {
		third = third.record(r)
	}
	if len(third.Rounds) != 32 || third.Rounds[0].Number != 12 || third.Rounds[31].Number != 43 || third.Draws != 41 {
		t.Fatal(third)
	}
}
func TestSeriesOnlyFollowsThisFreePair(t *testing.T) {
	var series *FreeSeries
	series = series.record(freeDuel())
	for _, change := range []func(*Result){
		func(r *Result) { r.Guest = "C"; r.Winner = "C" }, func(r *Result) { r.LobbyServer = "NETWORKS_333" },
		func(r *Result) { r.Hosting = false }, func(r *Result) { r.room = "Another" },
		func(r *Result) { r.MultiTeam = true }, func(r *Result) { r.Protected = true },
	} {
		r := freeDuel()
		change(&r)
		next := series.record(r)
		if series.matches(r) || next == nil || next.Played != 1 {
			t.Fatal(r, next)
		}
	}
	r := freeDuel()
	r.Winner = "unrelated"
	if series.record(r) != series {
		t.Fatal("counted unrelated winner")
	}
	r = freeDuel()
	r.MatchID = "cup"
	if series.matches(r) || series.record(r) != nil {
		t.Fatal("included portal game")
	}
}
func TestSuggestionsOnlyIncludeFreeAvailableLocalTeams(t *testing.T) {
	var series *FreeSeries
	r := freeDuel()
	r.rememberTeams(pregame.Snapshot{MultiTeam: true, HostTeams: []string{"Amber", "Coral"}, GuestTeams: []string{"Blue", "Green"}})
	series = series.record(r)
	a := &attempt{room: r.room}
	a.offer.Server = r.LobbyServer
	v := pregame.Snapshot{Guest: "A", Host: "B", CanChoose: true, Teams: []string{"Blue", "Coral", "Amber"}, MultiTeam: true}
	if got := series.suggestions(a, v); !slices.Equal(got, []string{"Amber", "Coral"}) {
		t.Fatal(got)
	}
	v.HostTeams = []string{"Amber"}
	if got := series.suggestions(a, v); !slices.Equal(got, []string{"Coral"}) {
		t.Fatal(got)
	}
	v.Teams = []string{"Amber", "Blue"}
	if got := series.suggestions(a, v); len(got) > 0 {
		t.Fatal(got)
	}
	v.Teams = []string{"Coral"}
	v.Host = "Other"
	if got := series.suggestions(a, v); len(got) > 0 {
		t.Fatal("crossed peer", got)
	}
	v.Host = "B"
	a.match.ID = "league"
	if got := series.suggestions(a, v); len(got) > 0 {
		t.Fatal("crossed into ranked game", got)
	}
}
func TestFreeDuelDetailsAreLocalAndBoundToLaunch(t *testing.T) {
	r, game, stats := freeResultFiles("10", true)
	r.rememberTeams(pregame.Snapshot{HostTeam: "B", GuestTeam: "A"})
	got := readFreeFiles(t, r, game, stats, nil)
	if got.Winner != "Paul" || got.WinningTeam != "A" || len(got.Teams) != 2 || got.Teams[1].Health != 81 || got.Teams[0].Controller != 0 {
		t.Fatal(got)
	}
	game[264] ^= 1
	got = readFreeFiles(t, r, game, stats, nil)
	if got.Reason == "" || got.Winner != "" || len(got.Teams) != 0 {
		t.Fatal("stale setup", got)
	}
	r = freeDuel()
	r.MatchID = "ranked"
	r.describeDuel(w2file.Decision{Report: &w2file.Report{}, WinnerController: 1}, nil, nil)
	if len(r.Teams) != 0 || r.WinningTeam != "" {
		t.Fatal("extra free details for ranked game")
	}
}
