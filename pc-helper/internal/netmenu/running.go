package netmenu

import (
	"slices"

	"bngpilot/pc-helper/internal/pregame"
	"bngpilot/pc-helper/internal/roundpc"
)

// PlayingView is the agreed lineup at local process launch. No readiness
// flags, lobby IDs, host controls or setup chat survive the transition.
type PlayingView struct {
	Map       string          `json:"map"`
	Preview   string          `json:"preview,omitempty"`
	Players   []PlayingPlayer `json:"players"`
	MultiTeam bool            `json:"multiTeam,omitempty"`
}

type PlayingPlayer struct {
	Name  string   `json:"name"`
	Teams []string `json:"teams"`
}

func (a *attempt) playingAtLaunch(r *pregame.Round, setup pregame.Snapshot) *PlayingView {
	view := lineupAtLaunch(r, setup)
	// Only show the validated launch file. A previous draft can differ from
	// the final landscape, and a new generation could produce a different map.
	if terrain, ok := a.session.PreviewTerrain(); ok {
		if mask, err := roundpc.LandMask(r.Land, roundpc.Terrain(terrain)); err == nil {
			view.Preview = pregame.PreviewMask(mask)
		}
	}
	return view
}

func lineupAtLaunch(r *pregame.Round, v pregame.Snapshot) *PlayingView {
	view := &PlayingView{Map: v.Map}
	var names, teams []string
	switch {
	case r.Group != nil:
		names, teams = r.Group.Players, r.Group.Teams
	case r.Trio != nil:
		names, teams = r.Trio.Players[:], r.Trio.Teams[:]
	case v.MultiTeam:
		view.MultiTeam = true
		view.Players = []PlayingPlayer{
			{Name: r.Host, Teams: slices.Clone(v.HostTeams)},
			{Name: r.Guest, Teams: slices.Clone(v.GuestTeams)},
		}
		return view
	default:
		names = []string{r.Host, r.Guest}
		teams = []string{v.HostTeam, v.GuestTeam}
	}
	if len(names) == len(teams) {
		for i, name := range names {
			view.Players = append(view.Players, PlayingPlayer{Name: name, Teams: []string{teams[i]}})
		}
	}
	return view
}
