package netmenu

import (
	"slices"

	"bngpilot/pc-helper/internal/pregame"
	"bngpilot/pc-helper/internal/w2file"
)

// A series belongs only to this lobby session. The lobby identifies players
// by their current nicknames, never by their portal accounts. Only validated
// free results can advance the score. Previously published views stay immutable.
type FreeSeries struct {
	First            string      `json:"first"`
	Second           string      `json:"second"`
	Played           int         `json:"played"`
	WinsFirst        int         `json:"winsFirst"`
	WinsSecond       int         `json:"winsSecond"`
	Draws            int         `json:"draws"`
	Rounds           []FreeRound `json:"rounds"`
	server, room     string
	multi, protected bool
	localTeams       []string
	roster           *groupRoster
	local            string
}

type FreeRound struct {
	Number  int    `json:"number"`
	Winner  string `json:"winner"`
	Host    string `json:"host"`
	Draw    bool   `json:"draw"`
	Seconds int    `json:"seconds"`
	Map     string `json:"map"`
	Profile string `json:"profile"`
}

func (r Result) opponent() string {
	if r.Hosting {
		return r.Guest
	}
	return r.Host
}

func (r *Result) rememberTeams(v pregame.Snapshot) {
	r.mapName, r.profile, r.MultiTeam = v.Map, v.Profile, v.MultiTeam
	if v.MultiTeam {
		r.hostTeams, r.guestTeams = slices.Clone(v.HostTeams), slices.Clone(v.GuestTeams)
	} else {
		r.hostTeams, r.guestTeams = []string{v.HostTeam}, []string{v.GuestTeam}
	}
}

func (r *Result) describeDuel(d w2file.Decision, game, stats []byte) {
	if d.Report == nil || len(r.hostTeams) != 1 || len(r.guestTeams) != 1 {
		return
	}
	names := [2]string{r.hostTeams[0], r.guestTeams[0]}
	if r.MatchID != "" && (r.MatchGame == "" || r.MatchRoom == "" || r.MatchMode != "bng" && r.MatchMode != "roper" ||
		!w2file.DuelTeamsMatch(game, stats, names)) {
		return
	}
	for i, team := range names {
		r.Teams = append(r.Teams, w2file.FreeTeam{Controller: i, Name: team, Health: d.Health[i], Forfeited: d.Forfeited[i]})
		if !r.Draw && d.WinnerController == i {
			r.WinningTeam = team
		}
	}
}

func (s *FreeSeries) matches(r Result) bool {
	if s == nil || r.Trio || r.MatchID != "" || s.server != r.LobbyServer || s.room != r.room || s.multi != r.MultiTeam || s.protected != r.Protected {
		return false
	}
	local := r.Guest
	if r.Hosting {
		local = r.Host
	}
	return s.local == local && (s.First == r.Host && s.Second == r.Guest || s.First == r.Guest && s.Second == r.Host)
}

func (s *FreeSeries) record(r Result) *FreeSeries {
	if r.Trio || r.MatchID != "" || r.Host == "" || r.Guest == "" || r.Host == r.Guest || r.room == "" || r.LobbyServer == "" {
		return nil
	}
	if !s.matches(r) {
		s = nil
	}
	if r.Reason != "" || r.Seconds < 0 || !r.Draw && r.Winner != r.Host && r.Winner != r.Guest {
		return s
	}
	next := FreeSeries{First: r.Host, Second: r.Guest, multi: r.MultiTeam, protected: r.Protected, server: r.LobbyServer, room: r.room}
	if s != nil {
		next = *s
	}
	next.local, next.localTeams = r.Guest, slices.Clone(r.guestTeams)
	if r.Hosting {
		next.local, next.localTeams = r.Host, slices.Clone(r.hostTeams)
	}
	next.roster = r.rematchDuel
	next.Played++
	switch {
	case r.Draw:
		next.Draws++
	case r.Winner == next.First:
		next.WinsFirst++
	default:
		next.WinsSecond++
	}
	const limit = 32
	last := next.Rounds
	if len(last) >= limit {
		last = last[len(last)-(limit-1):]
	}
	next.Rounds = append(slices.Clone(last), FreeRound{Number: next.Played, Host: r.Host, Winner: r.Winner,
		Seconds: r.Seconds, Draw: r.Draw, Map: r.mapName, Profile: r.profile})
	return &next
}

func (s *FreeSeries) suggestions(a *attempt, v pregame.Snapshot) []string {
	if s == nil || v.Trio || a.match.ID != "" || !v.CanChoose || s.server != a.offer.Server || s.room != a.room ||
		s.multi != v.MultiTeam || s.protected != a.offer.Protected {
		return nil
	}
	local, other := v.Guest, v.Host
	if a.hosting {
		local, other = v.Host, v.Guest
		if other == "" && a.duel != nil {
			other = a.duel.peer
		}
	}
	if local != s.local || (other != "" && other != s.First && other != s.Second) {
		return nil
	}
	var selected []string
	for _, name := range s.localTeams {
		if name != "" && slices.Contains(v.Teams, name) && name != v.HostTeam && name != v.GuestTeam &&
			!slices.Contains(v.HostTeams, name) && !slices.Contains(v.GuestTeams, name) {
			selected = append(selected, name)
		}
	}
	return selected
}
