package netmenu

import (
	"errors"

	"bngpilot/pc-helper/internal/lobby"
	"bngpilot/pc-helper/internal/pregame"
)

var errGroupChanged = errors.New("Die Gruppe hat sich geändert. Prüft die Spieler im Raum und eröffnet eine neue Partie.")

// Local to the menu actor. Neither names, previous passwords nor seat
// assignments can be supplied by a command from the WebView.
type groupRoster struct {
	server, room, local string
	roomID              int
	connection          uint64
	players             map[string]int
}

func (g *groupRoster) present(v lobby.Snapshot) bool {
	if g == nil || !v.Connected || v.Connecting || v.Reconnecting || v.Connection != g.connection ||
		v.RoomID != g.roomID || v.Server != g.server || v.RoomName != g.room || v.Nickname != g.local {
		return false
	}
	for name, id := range g.players {
		if id <= 0 || groupRoomPlayer(v, name) != id {
			return false
		}
		// A second, differently named player with the same ID is ambiguous.
		for _, p := range v.Players {
			if p.ID == id && p.Name != name {
				return false
			}
		}
	}
	return true
}

func (r *Result) bindGroupReturn(a *attempt, v lobby.Snapshot) {
	r.rematchGroup, r.CanGroupRematch = nil, false
	count := a.seatCount()
	if !r.Trio || !a.groupPlay() || r.MatchID != "" || a.match.ID != "" || r.Reason != "" || r.MultiTeam ||
		count < 3 || count > len(a.seatIDs) || r.GroupSize != a.groupSize ||
		len(r.Players) != count || len(r.Teams) != count || r.Host != r.Players[0] || r.Guest != r.Players[1] ||
		r.Hosting != a.hosting || r.Hosting != (a.nickname == r.Host) || a.offer.RoomID <= 0 ||
		a.returnConnection == 0 || v.Published != nil || !supportsAliasSelection(r.LobbyServer) || r.room == "" {
		return
	}
	g := &groupRoster{server: r.LobbyServer, room: r.room, local: a.nickname, roomID: a.offer.RoomID,
		connection: a.returnConnection, players: make(map[string]int, count)}
	for i, name := range r.Players {
		id := groupRoomPlayer(v, name)
		// Only the prior host logs back in when withdrawing its offer.
		if name == "" || id == 0 || (i != 0 && id != a.seatIDs[i]) {
			return
		}
		g.players[name] = id
	}
	if len(g.players) == count && g.players[a.nickname] != 0 && g.present(v) {
		r.rematchGroup, r.CanGroupRematch = g, true
	}
}

func (r *Result) canReopen(v lobby.Snapshot) bool {
	return r != nil && r.CanGroupRematch && r.Trio && !r.MultiTeam && r.MatchID == "" &&
		r.Reason == "" && v.Published == nil && r.rematchGroup.present(v)
}

func (r *Result) groupOffer(q Command, v lobby.Snapshot) (Command, error) {
	if q.Action != "again-group" || q.RoomID != v.RoomID || q.Connection != v.Connection ||
		q.MatchID != "" || q.GameID != 0 || q.Title != "" || q.Trio || q.AutoTrio || q.MultiTeam ||
		q.GroupSize != 0 || q.Settings != (pregame.Settings{}) || !r.canReopen(v) {
		return Command{}, lobby.ErrStale
	}
	if !r.Protected && q.Password != "" {
		return Command{}, lobby.ErrStale
	}
	next, err := newOffer(q, r.Protected, pregame.Settings{})
	if err != nil {
		return Command{}, err
	}
	next.Trio, next.GroupSize, next.rematchGroup = r.GroupSize == 0, r.GroupSize, r.rematchGroup
	return next, nil
}
