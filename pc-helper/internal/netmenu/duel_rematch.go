package netmenu

import (
	"strings"
	"time"

	"bngpilot/pc-helper/internal/lobby"
	"bngpilot/pc-helper/internal/pregame"
)

// A lobby seat is evidence of continuity in this room only. The legacy
// protocol has no account identity and a host withdraws by logging in again.
// A missing seat must never prevent a classic player from playing the round.
type duelReturn struct {
	groupRoster
	host, guest string
	gameID      int
	waiting     bool
	deadline    time.Time
}

func (a *attempt) rememberDuel(v lobby.Snapshot, setup pregame.Snapshot) {
	if a.match.ID != "" || a.groupPlay() || setup.Trio || setup.Host == "" || setup.Guest == "" ||
		setup.Hosting != a.hosting || strings.EqualFold(setup.Host, setup.Guest) || !supportsAliasSelection(v.Server) ||
		!sameRoom(a.offer, v) || a.room == "" || a.room != v.RoomName || a.nickname != v.Nickname ||
		a.offer.GameID <= 0 || a.offer.RelayName != setup.Host {
		return
	}
	local := setup.Guest
	if a.hosting {
		local = setup.Host
	}
	if local != a.nickname {
		return
	}
	if a.pair != nil || a.pairLost {
		return
	}
	g := groupRoster{server: v.Server, room: a.room, roomID: v.RoomID, local: local, connection: v.Connection,
		players: map[string]int{setup.Host: groupRoomPlayer(v, setup.Host), setup.Guest: groupRoomPlayer(v, setup.Guest)}}
	if !g.present(v) {
		return
	}
	a.pair = &duelReturn{groupRoster: g, host: setup.Host, guest: setup.Guest, gameID: a.offer.GameID, waiting: true}
}

// A normal setup permits changing opponents. Never silently carry an old
// series or a previous guest's slot over to the new pairing.
func (a *attempt) observeSetupSeats(v lobby.Snapshot, setup pregame.Snapshot) {
	if p := a.pair; p != nil && (p.host != setup.Host || p.guest != setup.Guest || !p.present(v)) {
		a.pair = nil
		a.pairLost = true
	}
	a.rememberDuel(v, setup)
}

// Capture the one controlled change of host ID after publication ends.
// A guest never reconnects for this withdrawal. Once bound, losing either
// seat disables direct rematches for the rest of this result.
func (a *attempt) observeReturn(v lobby.Snapshot) {
	p := a.pair
	if p == nil {
		return
	}
	if !p.waiting {
		if v.Published != nil || !p.present(v) {
			a.pair = nil
		}
		return
	}
	if time.Now().After(p.deadline) || !v.Connected || v.Connecting || v.Reconnecting || v.Connection != p.connection ||
		v.Server != p.server || v.Nickname != p.local || v.RoomID != p.roomID || v.RoomName != p.room ||
		v.Published != nil || groupRoomPlayer(v, p.guest) != p.players[p.guest] {
		a.pair = nil
		return
	}
	hostID := groupRoomPlayer(v, p.host)
	for _, player := range v.Players {
		if player.ID == p.players[p.guest] && player.Name != p.guest ||
			hostID == 0 && strings.EqualFold(player.Name, p.host) {
			a.pair = nil
			return
		}
	}
	for _, game := range v.Games {
		if game.ID == p.gameID {
			if hostID != 0 && hostID != p.players[p.host] {
				a.pair = nil
			}
			return
		}
	}
	if hostID == 0 {
		return
	}
	p.players[p.host] = hostID
	p.waiting = false
	if !p.present(v) {
		a.pair = nil
	}
}

func (a *attempt) afterWithdrawal(v lobby.Snapshot, withdrawn bool) {
	p := a.pair
	if p == nil {
		return
	}
	// Bound the exceptional host transition to the first heartbeat (45 s) plus delivery time.
	p.deadline = time.Now().Add(time.Minute)
	if a.hosting {
		if !withdrawn || v.Connection == 0 || v.Connection == p.connection {
			a.pair = nil
			return
		}
		p.connection = v.Connection
	}
	a.observeReturn(v)
}

func (r *Result) bindDuelReturn(a *attempt, v lobby.Snapshot) {
	a.observeReturn(v)
	p := a.pair
	if p == nil || p.waiting || r.MatchID != "" || a.match.ID != "" || r.Trio || r.GroupSize != 0 ||
		r.Reason != "" || r.Host != p.host || r.Guest != p.guest || r.Hosting != a.hosting ||
		r.LobbyServer != p.server || r.room != p.room || r.Protected != a.offer.Protected {
		return
	}
	r.rematchDuel = &p.groupRoster
	r.CanDuelRematch = true
}

func (r *Result) canHostDuel(v lobby.Snapshot) bool {
	return r != nil && r.CanDuelRematch && !r.Trio && r.GroupSize == 0 && r.MatchID == "" && r.Reason == "" &&
		v.Published == nil && r.rematchDuel.present(v)
}

func (r *Result) duelOffer(q Command, v lobby.Snapshot) (Command, error) {
	want := Command{Action: "again", Attempt: q.Attempt, Connection: v.Connection, RoomID: v.RoomID, Password: q.Password}
	if q != want || r == nil || !r.Protected && q.Password != "" {
		return Command{}, lobby.ErrStale
	}
	if !r.canHostDuel(v) {
		return Command{}, errDuelChanged
	}
	next, err := newOffer(q, r.Protected, r.settings)
	if err != nil {
		return Command{}, err
	}
	next.Action = "host-duel"
	next.MultiTeam = r.MultiTeam
	next.duel = &duelTarget{groupRoster: *r.rematchDuel, peer: r.opponent(), multi: r.MultiTeam}
	return next, nil
}
