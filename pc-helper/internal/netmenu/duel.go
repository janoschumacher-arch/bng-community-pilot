package netmenu

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"bngpilot/pc-helper/internal/dptransport"
	"bngpilot/pc-helper/internal/lobby"
	"bngpilot/pc-helper/internal/pregame"
)

var errDuelChanged = errors.New("Die Spieler oder das Angebot für das freie Duell haben sich geändert. Wähle deinen Gegner im Raum erneut aus.")

// Lobby IDs are scoped to the original room and connection. DirectPlay
// reports a name with a separate sender ID, never a portal identity.
type duelTarget struct {
	groupRoster
	peer                    string
	joined, released, multi bool
	check                   func() error
	send, hold              func(uint32, []byte) error
}

func (s Snapshot) selectDuel(q Command, v lobby.Snapshot) (*duelTarget, error) {
	want := Command{Action: "host-duel", Attempt: s.Attempt, Connection: v.Connection, RoomID: v.RoomID,
		PeerID: q.PeerID, Peer: q.Peer, Password: q.Password}
	if q != want || s.Phase != "idle" || s.Result != nil || s.Setup != nil || s.Offer != nil || s.MatchID != "" ||
		v.Connection == 0 || v.RoomID <= 0 || v.RoomName == "" || v.Nickname == "" || !supportsAliasSelection(v.Server) ||
		q.PeerID <= 0 || strings.TrimSpace(q.Peer) == "" || strings.EqualFold(q.Peer, v.Nickname) {
		return nil, lobby.ErrStale
	}
	d := &duelTarget{peer: q.Peer, groupRoster: groupRoster{
		server: v.Server, connection: v.Connection, roomID: v.RoomID, room: v.RoomName, local: v.Nickname,
		players: map[string]int{v.Nickname: groupRoomPlayer(v, v.Nickname), q.Peer: q.PeerID},
	}}
	if !d.available(s.Lobby) || !d.available(v) {
		return nil, errDuelChanged
	}
	return d, nil
}

func (d *duelTarget) available(v lobby.Snapshot) bool {
	return v.Published == nil && d.present(v)
}

func (d *duelTarget) refresh(ctx context.Context, c *lobby.Client) error {
	if !d.available(c.Snapshot()) {
		return errDuelChanged
	}
	if err := c.Refresh(ctx); err != nil {
		return err
	}
	if !d.available(c.Snapshot()) {
		return errDuelChanged
	}
	return nil
}

func (a *attempt) duelRoom(v lobby.Snapshot) error {
	d := a.duel
	if !a.hosting || a.groupPlay() || a.match.ID != "" || a.nickname != d.local || a.room != d.room ||
		a.offer.Name != offerTitle(d.local, d.server, d.multi) || a.offer.RelayName != d.local || !d.present(v) || a.checkListedOffer(v, d.multi) != nil {
		return errDuelChanged
	}
	return nil
}

func (a *attempt) checkDuel(v lobby.Snapshot, setup pregame.Snapshot) error {
	if !setup.Hosting || setup.Trio || setup.MultiTeam != a.duel.multi || setup.Host != a.duel.local || setup.Guest != a.duel.peer {
		return errDuelChanged
	}
	return a.duelRoom(v)
}

// Use the ordinary free host negotiation, including its existing opponent
// filter. Revalidate the two lobby seats before accepting a guest and again
// before sending the final launch message after terrain generation.
func (a *attempt) bindDuel(cfg *pregame.Config, check func() error) {
	d := a.duel
	cfg.Opponent = d.peer
	d.check, d.send = check, cfg.Send
	cfg.Send = func(to uint32, data []byte) error {
		if d.hold != nil {
			return d.hold(to, data)
		}
		if !a.session.WaitingForLaunch() {
			return d.send(to, data)
		}
		if !d.joined || d.released {
			return errDuelChanged
		}
		if err := check(); err != nil {
			return err
		}
		if err := d.send(to, data); err != nil {
			return err
		}
		d.released = true
		return nil
	}
}

// Session.Receive compares names case-insensitively and only records the
// guest after building its welcome. Hold that one synchronous reply until
// the exact name and both original lobby IDs have also been checked. Do
// not interpret, alter or replay any part of the legacy protocol.
func (a *attempt) receiveDuel(e dptransport.Event) error {
	d := a.duel
	if d.joined || e.Player == 0 {
		if err := a.session.Receive(e.Player, e.Data); err != nil {
			return err
		}
		if e.Player == 0 && a.session.Snapshot().Guest == "" {
			d.joined = false
		}
		return nil
	}
	var welcome [][]byte
	d.hold = func(to uint32, data []byte) error {
		if to != e.Player {
			return errDuelChanged
		}
		welcome = append(welcome, bytes.Clone(data))
		return nil
	}
	err := a.session.Receive(e.Player, e.Data)
	d.hold = nil
	if err != nil {
		return err
	}
	guest := a.session.Snapshot().Guest
	if guest == "" && len(welcome) == 0 {
		return nil // unrelated guest ignored by the normal session
	}
	if guest != d.peer || len(welcome) == 0 {
		return errDuelChanged
	}
	if err := d.check(); err != nil {
		return err
	}
	for _, data := range welcome {
		if err := d.send(e.Player, data); err != nil {
			return err
		}
	}
	d.joined = true
	return nil
}
