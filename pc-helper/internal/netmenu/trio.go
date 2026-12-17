package netmenu

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/dptransport"
	"bngpilot/pc-helper/internal/lobby"
	"bngpilot/pc-helper/internal/pregame"
)

const trioPrefix = "3P "

type preparation interface {
	Snapshot() pregame.Snapshot
	PreviewTerrain() (pregame.Terrain, bool)
	WaitingForTeamReply() bool
	WaitingForLaunch() bool
	Receive(uint32, []byte) error
	ChooseTeam(int) error
	ChangeTeam(int) error
	ReleaseTeam(string) error
	TeamRevision() uint32
	SetReady(uint32, bool) error
	SendChat(uint32, string) error
	Configure(pregame.Settings) error
	Start() error
	TakeRound() *pregame.Round
}

func (a *attempt) begin(cfg pregame.Config) error {
	if a.groupPlay() {
		var s *pregame.Trio
		var err error
		if a.trio {
			s, err = pregame.NewTrio(cfg)
		} else {
			s, err = pregame.NewGroup(cfg, a.groupSize)
		}
		if err != nil {
			return err
		}
		a.session = s
	} else {
		s, err := pregame.New(cfg)
		if err != nil {
			return err
		}
		a.session = s
	}
	return nil
}

func (a *attempt) receive(e dptransport.Event) error {
	if a.duel != nil {
		return a.receiveDuel(e)
	}
	if s, ok := a.session.(*pregame.Trio); ok {
		if e.System {
			return s.System(e.Data)
		}
		return s.ReceiveNamed(e.Player, e.Name, e.Data)
	}
	return a.session.Receive(e.Player, e.Data)
}

func trioOffer(o lobby.GameOffer) bool {
	return o.RelayName != "" && o.Name == trioPrefix+o.RelayName
}

// A Frag-Net title can be the literal nickname "3P Paul". Only the
// resolved owner distinguishes that duel from a marked game hosted by Paul.
func (q Command) validTrioHint(server string) bool {
	return !q.AutoTrio || q.validTrio() && q.Action == "join" && server == lobby.FragNet && strings.HasPrefix(q.Title, trioPrefix)
}

func (q Command) resolvedTrio(o lobby.GameOffer) bool {
	return q.Trio && (!q.AutoTrio || trioOffer(o))
}

func (q Command) validTrio() bool {
	return q.Trio && q.GroupSize == 0 && !q.MultiTeam && q.MatchID == "" && q.rematchPeer == "" && q.Settings == (pregame.Settings{})
}

func groupPrefix(size int) string { return strconv.Itoa(size) + "P " }

func groupOfferSize(o lobby.GameOffer) int {
	if o.RelayName != "" {
		for size := 4; size <= 6; size++ {
			if o.Name == groupPrefix(size)+o.RelayName {
				return size
			}
		}
	}
	return 0
}

func (q Command) validGroup() bool {
	return q.GroupSize >= 4 && q.GroupSize <= 6 && !q.Trio && !q.AutoTrio && !q.MultiTeam &&
		q.MatchID == "" && q.rematchPeer == "" && q.Settings == (pregame.Settings{})
}

func (a *attempt) groupPlay() bool { return a.trio || a.groupSize != 0 }

// A visible name that also matches another entry after folding is ambiguous.
func groupRoomPlayer(v lobby.Snapshot, name string) int {
	id := 0
	for _, player := range v.Players {
		if !strings.EqualFold(player.Name, name) {
			continue
		}
		if id != 0 || player.ID <= 0 || player.Name != name {
			return 0
		}
		id = player.ID
	}
	return id
}

func (a *attempt) seatCount() int {
	if a.trio {
		return 3
	}
	return a.groupSize
}

func (m *Menu) refreshSeats(ctx context.Context, a *attempt) error {
	if err := m.lobby.Refresh(ctx); err != nil {
		return err
	}
	v := m.lobby.Snapshot()
	if a.groupPlay() {
		if err := a.checkListedOffer(v, true); err != nil {
			return err
		}
	}
	return m.checkPairing(a, v)
}

func (m *Menu) authorizeStart(ctx context.Context, a *attempt, v lobby.Snapshot) error {
	if a.groupPlay() || a.match.ID != "" || a.duel != nil {
		return m.refreshSeats(ctx, a)
	}
	return m.checkPairing(a, v)
}

// Bind controller numbers to the room's player IDs, independently of DirectPlay
// IDs and the shuffled team records. No assumptions about list order or size.
func (a *attempt) checkSeats(v lobby.Snapshot, s pregame.Snapshot) error {
	count := a.seatCount()
	if count < 3 || count > len(a.seatIDs) || !s.Trio || s.GroupSize != a.groupSize || s.MultiTeam ||
		a.match.ID != "" || len(s.Seats) != count || s.Seat < 0 || s.Seat >= count ||
		s.Hosting != a.hosting || (s.Seat == 0) != a.hosting || s.Seats[0].Name != a.offer.RelayName ||
		s.Seats[s.Seat].Name != a.nickname || a.nickname != v.Nickname {
		return lobby.ErrStale
	}
	var ids [6]int
	if g := a.rematchGroup; g != nil && (!a.hosting || len(g.players) != count || !g.present(v)) {
		return errGroupChanged
	}
	for i, seat := range s.Seats {
		if seat.Name == "" {
			return lobby.ErrStale
		}
		ids[i] = groupRoomPlayer(v, seat.Name)
		if g := a.rematchGroup; g != nil && g.players[seat.Name] != ids[i] {
			return errGroupChanged
		}
		if ids[i] == 0 || a.seatIDs[i] != 0 && a.seatIDs[i] != ids[i] {
			return errors.New("Die Spieler im Raum haben sich geändert. Bitte prüft die Aufstellung und verbindet euch neu.")
		}
		for _, previous := range ids[:i] {
			if ids[i] == previous {
				return lobby.ErrStale
			}
		}
	}
	a.seatIDs = ids
	return nil
}

func (a *attempt) checkRound(r *pregame.Round) error {
	if d := a.duel; d != nil && (!d.joined || !d.released || !r.Hosting || r.Host != d.local || r.Guest != d.peer ||
		r.Trio != nil || r.Group != nil || a.groupPlay() || a.match.ID != "") {
		return errDuelChanged
	}
	if a.groupSize != 0 {
		g := r.Group
		s := a.session.Snapshot()
		if a.match.ID != "" || r.Trio != nil || g == nil || s.GroupSize != a.groupSize || !s.Trio ||
			len(s.Seats) != a.groupSize || len(g.Players) != a.groupSize || len(g.Teams) != a.groupSize ||
			g.Controller < 0 || g.Controller >= a.groupSize || s.Seat != g.Controller ||
			r.Hosting != a.hosting || (g.Controller == 0) != a.hosting ||
			r.Host != g.Players[0] || r.Guest != g.Players[1] || len(g.Game) == 0 || len(g.Land) == 0 ||
			!bytes.Equal(g.Game, r.Game) || !bytes.Equal(g.Land, r.Land) {
			return lobby.ErrStale
		}
		for i, seat := range s.Seats {
			if seat.Name != g.Players[i] || seat.Team == "" || seat.Team != g.Teams[i] {
				return lobby.ErrStale
			}
		}
		return nil
	}
	t := r.Trio
	if r.Group != nil || a.trio != (t != nil) {
		return lobby.ErrStale
	}
	if t == nil {
		if a.match.ID != "" && (!a.ranked.released || !a.ranked.joined || r.Hosting != a.hosting ||
			!strings.EqualFold(r.Host, a.match.Host) || !strings.EqualFold(r.Guest, a.match.Opponent)) {
			return errPair
		}
		return nil
	}
	s := a.session.Snapshot()
	if !s.Trio || len(s.Seats) != 3 || s.Seat != t.Controller || r.Hosting != a.hosting ||
		r.Host != t.Players[0] || r.Guest != t.Players[1] || len(t.Game) == 0 || len(t.Land) == 0 ||
		!bytes.Equal(t.Game, r.Game) || !bytes.Equal(t.Land, r.Land) {
		return lobby.ErrStale
	}
	for i, seat := range s.Seats {
		if seat.Name != t.Players[i] || seat.Team == "" || seat.Team != t.Teams[i] {
			return lobby.ErrStale
		}
	}
	return nil
}

// Do not immediately send a guest departure while the host may still be
// delivering the other guest's release. Keep the original joiners online
// for the departure of the last guest. Simultaneous teardown risks a reset
// when the provider still has unread notifications. Never permit a missing
// release on a receiving peer.
func handoffHold(r *pregame.Round) time.Duration {
	if r.Group != nil {
		return groupHold(len(r.Group.Players), r.Group.Controller)
	}
	if r.Trio != nil {
		switch r.Trio.Controller {
		case 2:
			return 1200 * time.Millisecond
		case 1:
			return 1800 * time.Millisecond
		default:
			return 2400 * time.Millisecond
		}
	}
	if r.Hosting {
		return 1200 * time.Millisecond
	}
	return 0
}

func groupHold(size, controller int) time.Duration {
	return time.Duration(size-controller+1) * 600 * time.Millisecond
}

// These offsets share the same origin as the helper shutdown. At five
// and six seats the host must first spend 3.6 or 4.2 s releasing the relay.
// Reserve a full guest interval for its game to register before seat two.
// Keep the established four-player schedule for existing clients.
func groupGuestDelay(size, controller int) time.Duration {
	base := time.Second
	if size >= 5 {
		base = groupHold(size, 0)
	}
	return base + 4*time.Second*time.Duration(controller)
}

// Give the game time to create a new DirectPlay session, then let guests
// connect in the same order as the controllers in GAME.DAT.
func guestDelay(r *pregame.Round) time.Duration {
	if r.Group != nil {
		return groupGuestDelay(len(r.Group.Players), r.Group.Controller)
	}
	if r.Trio != nil {
		return (1 + time.Duration(r.Trio.Controller)*4) * time.Second
	}
	return 3800 * time.Millisecond
}
