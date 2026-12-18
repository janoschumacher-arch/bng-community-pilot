// Package netmenu serializes UI actions, lobby notifications, DirectPlay
// messages and process exits. Only its event loop owns an attempt.
package netmenu

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"bngpilot/pc-helper/internal/clientapp"
	"bngpilot/pc-helper/internal/dptransport"
	"bngpilot/pc-helper/internal/lobby"
	"bngpilot/pc-helper/internal/pregame"
	"bngpilot/pc-helper/internal/roundpc"
	"bngpilot/pc-helper/internal/w2file"
)

type Options struct {
	StateDir   string
	Controller *clientapp.Controller
	Publish    func(Snapshot)
	Apply      func(stateDir, source, dir string) error
	// Only startup code can select a fixture. The Wails bridge cannot
	// specify a network address, executable, profile or filename.
	dial     func(context.Context, string, string) (net.Conn, error)
	loopback bool
}
type Command struct {
	Action        string `json:"action"`
	Attempt       uint64 `json:"attempt"`
	Connection    uint64 `json:"connection"`
	Server        string `json:"server"`
	Nickname      string `json:"nickname"`
	Nation        int    `json:"nation"`
	RoomID        int    `json:"roomId"`
	SourceRoomID  int    `json:"sourceRoomId,omitempty"`
	Room          string `json:"room"`
	GameID        int    `json:"gameId"`
	Title         string `json:"title"`
	Protected     bool   `json:"protected"`
	Password      string `json:"password"`
	MatchID       string `json:"matchId"`
	Text          string `json:"text"`
	PeerID        int    `json:"peerId"`
	Peer          string `json:"peer"`
	Team          int    `json:"team"`
	TeamName      string `json:"teamName"`
	TeamRevision  uint32 `json:"teamRevision"`
	DoorRevision  uint32 `json:"doorRevision"`
	DoorClosed    bool   `json:"doorClosed"`
	ReadyRevision uint32 `json:"readyRevision"`
	Ready         bool   `json:"ready"`

	rematchGroup *groupRoster
	duel         *duelTarget
	Trio         bool             `json:"trio"`
	AutoTrio     bool             `json:"autoTrio"`
	GroupSize    int              `json:"groupSize,omitempty"`
	MultiTeam    bool             `json:"multiTeam"`
	Settings     pregame.Settings `json:"settings"`
}
type Snapshot struct {
	Countries       []lobby.Country `json:"countries"`
	owner           string
	AccountRevision uint64            `json:"accountRevision,omitempty"`
	Revision        uint64            `json:"revision"`
	Attempt         uint64            `json:"attempt"`
	Phase           string            `json:"phase"`
	LocalOnly       bool              `json:"localOnly"`
	Error           string            `json:"error"`
	Status          string            `json:"status"`
	Lobby           lobby.Snapshot    `json:"lobby"`
	Places          Places            `json:"places"`
	Setup           *pregame.Snapshot `json:"setup"`
	Playing         *PlayingView      `json:"playing,omitempty"`
	PreviewStatus   string            `json:"previewStatus,omitempty"`
	MatchID         string            `json:"matchId"`
	DuelPeer        string            `json:"duelPeer,omitempty"`
	Offer           *lobby.GameOffer  `json:"offer"`
	Result          *Result           `json:"result"`
	Series          *FreeSeries       `json:"series,omitempty"`
	SuggestedTeams  []string          `json:"suggestedTeams,omitempty"`
}
type Result struct {
	Protected             bool   `json:"protected"`
	LobbyServer           string `json:"lobbyServer,omitempty"`
	room                  string
	settings              pregame.Settings
	hostTeams, guestTeams []string
	mapName, profile      string
	Host                  string   `json:"host"`
	Guest                 string   `json:"guest"`
	Hosting               bool     `json:"hosting"`
	MatchID               string   `json:"matchId"`
	MatchGame             string   `json:"matchGame,omitempty"`
	MatchRoom             string   `json:"matchRoom,omitempty"`
	MatchMode             string   `json:"matchMode,omitempty"`
	Winner                string   `json:"winner"`
	Draw                  bool     `json:"draw"`
	MultiTeam             bool     `json:"multiTeam,omitempty"`
	Trio                  bool     `json:"trio,omitempty"`
	Players               []string `json:"players,omitempty"`
	lineup                w2file.TrioPlayers
	GroupSize             int `json:"groupSize,omitempty"`
	groupTeams            []string
	localController       int
	CanDuelRematch        bool `json:"canDuelRematch"`
	rematchDuel           *groupRoster
	CanGroupRematch       bool `json:"canGroupRematch,omitempty"`
	rematchGroup          *groupRoster
	WinningTeam           string            `json:"winningTeam,omitempty"`
	Teams                 []w2file.FreeTeam `json:"teams,omitempty"`
	gameHash              [32]byte
	Seconds               int    `json:"seconds"`
	Reason                string `json:"reason"`
}
type call struct {
	cmd   Command
	reply chan Snapshot
}
type preparationInterrupt struct {
	attempt, connection uint64
	stop                context.CancelFunc
}
type Menu struct {
	o         Options
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	busy      atomic.Bool
	changes   chan struct{}
	calls     chan call
	lobby     *lobby.Client
	mu        sync.RWMutex
	interrupt *preparationInterrupt
	stopLogin context.CancelFunc
	latest    Snapshot
	state     Snapshot
	current   *attempt
	series    *FreeSeries
}
type attempt struct {
	nation           int
	stop             context.CancelFunc
	profile          *roundpc.Profile
	maps             mapPreview
	peer             *dptransport.Peer
	session          preparation
	trio             bool
	nickname         string
	groupSize        int
	seatIDs          [6]int
	rematchGroup     *groupRoster
	duel             *duelTarget
	returnConnection uint64
	pair             *duelReturn
	pairLost         bool
	offer            lobby.GameOffer
	room             string
	match            clientapp.MatchView
	ranked           rankedBinding
	hosting, waiting bool
	deadline         time.Time
	startedCheck     time.Time
	teamDeadline     time.Time
	process          roundpc.Process
	players          Result
}

// Local connects a desktop process to the project's fixed local fixture.
// Production endpoints and arbitrary destination overrides are unavailable.
func Local(o Options) *Menu {
	o.loopback = true
	o.dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp4", "127.0.0.1:17129")
	}
	return New(o)
}

func New(o Options) *Menu {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Menu{o: o, ctx: ctx, cancel: cancel, done: make(chan struct{}), changes: make(chan struct{}, 1), calls: make(chan call)}
	m.lobby = lobby.New(lobby.Options{DialContext: o.dial, OnSnapshot: func(lobby.Snapshot) { m.lobbyChanged() }})
	m.state.Phase = "idle"
	m.state.Countries = lobby.Countries()
	m.state.LocalOnly = o.loopback
	m.state.Places = readPlaces(m.placesPath())
	m.emit()
	go m.run()
	return m
}

func (m *Menu) lobbyChanged() {
	select {
	case m.changes <- struct{}{}:
	default:
	}
}

func (m *Menu) Close() { m.cancel(); <-m.done }
func (m *Menu) Snapshot() Snapshot {
	m.mu.RLock()
	s := m.latest
	m.mu.RUnlock()
	return s.visibleTo(m.o.Controller)
}

func (s Snapshot) visibleTo(c *clientapp.Controller) Snapshot {
	// After the game exits only Result carries the match ID. Filter the
	// copy so a verified return to the original account can still show it.
	id := s.MatchID
	if id == "" && s.Result != nil {
		id = s.Result.MatchID
	}
	if id == "" && s.owner == "" {
		return s
	}
	if c != nil && (s.Result == nil || s.Result.MatchID == id) {
		if revision, ok := c.VerifiedMatchRevision(s.owner, id); ok {
			s.AccountRevision = revision
			return s
		}
	}
	s.AccountRevision = 0
	s.MatchID, s.Result, s.Setup, s.Playing = "", nil, nil, nil
	s.Offer, s.PreviewStatus, s.SuggestedTeams = nil, "", nil
	return s
}
func (m *Menu) Do(cmd Command) Snapshot {
	if cmd.Action == "snapshot" {
		return m.Snapshot()
	}
	if cmd.Action == "cancel-connect" {
		// This command may interrupt only the login visible to the caller.
		// Never queue it as a disconnect for a subsequent session.
		m.mu.Lock()
		s := m.latest
		valid := m.stopLogin != nil && s.Attempt == cmd.Attempt && s.Lobby.Connection == cmd.Connection &&
			s.Lobby.Connecting && !s.Lobby.Reconnecting
		if valid {
			m.stopLogin()
		}
		m.mu.Unlock()
		s = m.Snapshot()
		if !valid {
			s.Error = lobby.ErrStale.Error()
		}
		return s
	}
	if cmd.Action == "cancel-prepare" {
		// A preparation and its finished lineup have the same IDs. Never
		// queue a late interrupt as a request to leave that lineup. Consume
		// the handle once, even if cleanup keeps the actor busy for a while.
		m.mu.Lock()
		s, p := m.latest, m.interrupt
		if p != nil && s.Phase == "preparing" && p.attempt == cmd.Attempt && p.connection == cmd.Connection &&
			s.Attempt == cmd.Attempt && s.Lobby.Connection == cmd.Connection {
			m.interrupt = nil
			p.stop()
		} else {
			s.Error = lobby.ErrStale.Error()
		}
		m.mu.Unlock()
		return s.visibleTo(m.o.Controller)
	}
	if !m.busy.CompareAndSwap(false, true) {
		s := m.Snapshot()
		s.Error = "Eine Aktion ist noch in Arbeit."
		return s
	}
	defer m.busy.Store(false)
	reply := make(chan Snapshot, 1)
	select {
	case <-m.done:
		return m.Snapshot()
	case m.calls <- call{cmd, reply}:
	}
	return <-reply
}
func (m *Menu) emit() {
	m.emitLobby(m.lobby.Snapshot())
}

func (m *Menu) emitLobby(v lobby.Snapshot) {
	m.state.Revision++
	m.state.Lobby = v
	m.state.Setup = nil
	m.state.DuelPeer = ""
	if m.state.Phase != "playing" {
		m.state.Playing = nil
	}
	m.state.Series = nil
	m.state.SuggestedTeams = nil
	if r := m.state.Result; r != nil && r.CanDuelRematch && !r.canHostDuel(v) {
		// Keep an already displayed score immutable, but never restore a
		// button just because a later roster reuses the same name.
		updated := *r
		updated.CanDuelRematch, updated.rematchDuel = false, nil
		m.state.Result = &updated
		if m.series != nil {
			// Leave the old score visible in the final result only.
			score := *m.series
			score.roster = nil
			m.series = &score
		}
	}
	if m.state.Result == nil && m.series != nil && (m.current == nil || m.current.process.Done == nil) &&
		(!m.series.roster.present(v) || m.current == nil && v.Published != nil) {
		m.series = nil
	}
	if r := m.state.Result; r != nil && r.CanGroupRematch && !r.canReopen(v) {
		// Never change a previously published result, or revive a departed
		// player's place when a later room update reuses the same name.
		updated := *r
		updated.CanGroupRematch, updated.rematchGroup = false, nil
		m.state.Result = &updated
	}
	if r := m.state.Result; r != nil && r.MatchID == "" && m.series.matches(*r) {
		m.state.Series = m.series
	}
	m.state.PreviewStatus = ""
	if a := m.current; a != nil && a.session != nil {
		a.teamDeadline = teamReplyDeadline(a.teamDeadline, time.Now(), a.session.WaitingForTeamReply())
		v := a.session.Snapshot()
		// A negotiated IMG is the drawing supplied to LANDGEN. Even for
		// hand-drawn maps only the verified LAND mask describes the round.
		v.Preview = ""
		if t, ok := a.session.PreviewTerrain(); ok {
			if m.state.Phase == "setup" {
				a.maps.selectMap(t)
			}
			v.Preview, m.state.PreviewStatus = a.maps.snapshot(t)
		} else {
			a.maps.clear()
		}
		m.state.Setup = &v
		if a.duel != nil {
			m.state.DuelPeer = a.duel.peer
		}
		m.state.SuggestedTeams = m.series.suggestions(a, v)
	}
	m.mu.Lock()
	m.latest = m.state
	m.mu.Unlock()
	if m.o.Publish != nil {
		m.o.Publish(m.Snapshot())
	}
}

func teamReplyDeadline(previous, now time.Time, waiting bool) time.Time {
	if !waiting {
		return time.Time{}
	}
	if previous.IsZero() {
		return now.Add(45 * time.Second)
	}
	return previous
}

func (m *Menu) run() {
	defer close(m.done)
	defer m.o.Controller.ReleaseLobby()
	defer m.lobby.Close()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		var events <-chan dptransport.Event
		var exit <-chan error
		var previewReady <-chan struct{}
		a := m.current
		if a != nil {
			if a.peer != nil {
				events = a.peer.Events
			}
			exit = a.process.Done
			previewReady = a.maps.ready
		}
		select {
		case <-m.ctx.Done():
			if exit == nil {
				m.discard(false)
			} else {
				// Never terminate the user's game on desktop shutdown.
				go func() { <-exit; _ = a.profile.Close() }()
			}
			return
		case <-previewReady:
			a.maps.ready = nil
			m.emit()
		case c := <-m.calls:
			m.state.Error = ""
			if err := m.handle(c.cmd); err != nil {
				// A local command can also fail permanently (e.g. LANDGEN).
				// No network event is guaranteed to follow in that case.
				if a := m.current; a != nil && a.groupPlay() && a.session != nil {
					if s, ok := a.session.(*pregame.Trio); ok && s.Failure() != nil {
						err = m.failed(s.Failure())
					}
				}
				m.state.Error = err.Error()
			}
			m.emit()
			c.reply <- m.Snapshot()
		case <-m.changes:
			v := m.lobby.Snapshot()
			if a != nil && exit != nil {
				a.observeReturn(v)
			} else if a != nil && a.session != nil && !a.groupPlay() && a.match.ID == "" {
				a.observeSetupSeats(v, a.session.Snapshot())
			}
			if a != nil && exit == nil && !sameRoom(a.offer, v) {
				m.failed(lobby.ErrStale)
			} else if a != nil && exit == nil && a.rematchGroup != nil && !a.rematchGroup.present(v) {
				m.failed(errGroupChanged)
			} else if a != nil && exit == nil && a.duel != nil {
				if err := a.duelRoom(v); err != nil {
					m.failed(err)
				}
			} else if a != nil && exit == nil && a.ranked.joined && !a.ranked.handoff {
				if err := a.rankedRoom(v); err != nil {
					m.failed(err)
				}
			}
			if m.current == nil && !v.Connected && !v.Connecting && !v.Reconnecting {
				// Classic launch must not remain locked behind a dead socket.
				m.o.Controller.ReleaseLobby()
			}
			if v.Connected && v.RoomID > 0 {
				m.remember(v)
			}
			m.emit()
		case e, ok := <-events:
			if !ok {
				m.failed(errors.New("Die Vorbereitung wurde getrennt."))
			} else if e.Err != nil {
				m.failed(e.Err)
			} else if err := a.timeout(time.Now()); err != nil {
				m.failed(err)
			} else if err := a.receive(e); err != nil {
				m.failed(err)
			} else {
				m.advance()
			}
			m.emit()
		case err := <-exit:
			m.finished(err)
			m.emit()
		case now := <-tick.C:
			if a != nil && exit == nil {
				if err := a.timeout(now); err != nil {
					m.failed(err)
					m.emit()
				}
			}
		}
	}
}

func (a *attempt) timeout(now time.Time) error {
	if !a.teamDeadline.IsZero() && !now.Before(a.teamDeadline) {
		return errors.New("Die Gegenseite hat die Aufstellung nicht bestätigt. Bitte erneut verbinden.")
	}
	if !a.deadline.IsZero() && !now.Before(a.deadline) {
		if a.session != nil && a.session.WaitingForLaunch() {
			return errors.New("Die Startfreigabe für die vorbereitete Karte ist ausgeblieben. Bitte erneut verbinden.")
		}
		return errors.New("Die Gegenstelle hat die Startprüfung nicht abgeschlossen. Bitte erneut verbinden.")
	}
	return nil
}

func sameRoom(o lobby.GameOffer, v lobby.Snapshot) bool {
	return v.Connected && o.Connection == v.Connection && o.RoomID != 0 && o.RoomID == v.RoomID && o.Server == v.Server
}

// Reuse only the host's own library keys. The legacy wire protocol does
// not necessarily provide an unambiguous local file name to a guest.
func hostSettings(s pregame.Snapshot) pregame.Settings {
	if !s.Hosting {
		return pregame.Settings{}
	}
	return pregame.Settings{Map: s.MapKey, Profile: s.Profile, Worms: s.Worms, Health: s.Health, TurnSeconds: s.TurnSeconds, RoundMinutes: s.RoundMinutes}
}

func newOffer(q Command, protected bool, settings pregame.Settings) (Command, error) {
	if protected && q.Password == "" {
		return Command{}, errors.New("Gib für die neue geschützte Partie ein Spielpasswort ein.")
	}
	return Command{Action: "host", Attempt: q.Attempt, Connection: q.Connection, RoomID: q.RoomID, Password: q.Password, Settings: settings}, nil
}

// Keep the menu actor in charge of snapshots while dial, login and the
// initial room list are pending. No other command or automatic reconnect
// can use stopLogin. The caller keeps the launch lock through Disconnect.
func (m *Menu) login(parent context.Context, q Command) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	ready := make(chan error, 1)
	go func() {
		ready <- m.lobby.ConnectNation(ctx, q.Server, q.Nickname, q.Nation, q.Room)
	}()
	for {
		select {
		case <-m.changes:
			if v := m.lobby.Snapshot(); v.Connecting && !v.Reconnecting {
				m.mu.Lock()
				m.stopLogin = cancel
				m.mu.Unlock()
				m.emitLobby(v)
			}
		case err := <-ready:
			m.mu.Lock()
			m.stopLogin = nil
			m.mu.Unlock()
			// A fast final state may have been coalesced with progress.
			// Run the usual room history and disconnect handling afterwards.
			m.lobbyChanged()
			switch ctx.Err() {
			case context.Canceled:
				return errors.New("Die Lobby-Anmeldung wurde abgebrochen.")
			case context.DeadlineExceeded:
				return errors.New("Die Lobby antwortet nicht rechtzeitig.")
			}
			return err
		}
	}
}

func (m *Menu) handle(q Command) error {
	v := m.lobby.Snapshot()
	if q.Attempt != m.state.Attempt || q.Connection != v.Connection {
		return lobby.ErrStale
	}
	ctx, cancel := context.WithTimeout(m.ctx, 25*time.Second)
	defer cancel()
	if q.Action == "favorite" {
		return m.favorite(q.Server, q.Room)
	}
	if q.Action == "private" {
		return m.lobby.SendPrivate(ctx, q.Connection, q.RoomID, q.PeerID, q.Peer, q.Text)
	}
	if q.Action == "chat" || q.Action == "refresh" {
		if q.RoomID != v.RoomID {
			return lobby.ErrStale
		}
		if q.Action == "chat" {
			if q.PeerID != 0 || q.Peer != "" {
				return lobby.ErrStale
			}
			return m.lobby.SendChat(ctx, q.Text)
		}
		return m.lobby.RefreshManual(ctx)
	}
	if a := m.current; a != nil {
		if a.process.Done != nil {
			return errors.New("Warte bis zum Ende der laufenden Runde.")
		}
		if q.Action == "cancel" {
			return m.discard(true)
		}
		if q.RoomID != v.RoomID || !sameRoom(a.offer, v) {
			return lobby.ErrStale
		}
		switch q.Action {
		case "team", "release-team", "change-team", "start", "ready", "door", "dismiss-guest":
			if q.TeamRevision != a.session.TeamRevision() {
				return errors.New("Die Aufstellung hat sich geändert. Prüfe deine Auswahl.")
			}
		}
		switch q.Action {
		case "ready", "setup-chat":
			if a.match.ID != "" || m.state.Phase != "setup" || q.ReadyRevision == 0 {
				return lobby.ErrStale
			}
			if q.Action == "ready" {
				if a.groupPlay() && q.Ready {
					if err := m.refreshSeats(ctx, a); err != nil {
						return m.failed(err)
					}
				}
				return a.session.SetReady(q.ReadyRevision, q.Ready)
			}
			return a.session.SendChat(q.ReadyRevision, q.Text)
		case "replace":
			s := a.session.Snapshot()
			if a.duel != nil || a.groupPlay() || !a.hosting || !s.CanConfigure || a.match.ID != "" || a.offer.GameID != q.GameID || v.Published == nil || *v.Published != a.offer {
				return lobby.ErrStale
			}
			next, err := newOffer(q, a.offer.Protected, hostSettings(s))
			if err != nil {
				return err
			}
			if err := m.discard(true); err != nil {
				return err
			}
			if m.state.Error != "" {
				return errors.New(m.state.Error)
			}
			// Withdrawal closes the owning socket. Accept only the explicitly
			// restored room and never reuse the previous connection number.
			restored := m.lobby.Snapshot()
			if !restored.Connected || restored.Published != nil || restored.Server != v.Server ||
				restored.Nickname != v.Nickname || restored.RoomID != v.RoomID || restored.RoomName != v.RoomName {
				return lobby.ErrStale
			}
			next.Connection = restored.Connection
			next.MultiTeam = s.MultiTeam
			return m.handle(next)
		case "team":
			return a.session.ChooseTeam(q.Team)
		case "door", "dismiss-guest":
			duel, ok := a.session.(*pregame.Session)
			if !ok || a.groupPlay() || !a.hosting || a.match.ID != "" || m.state.Phase != "setup" {
				return lobby.ErrStale
			}
			if q.Action == "dismiss-guest" {
				return duel.DismissGuest(q.Peer, q.DoorRevision, q.ReadyRevision)
			}
			return duel.SetDoor(q.DoorRevision, q.DoorClosed)
		case "release-team":
			if a.match.ID != "" {
				return errPair
			}
			return a.session.ReleaseTeam(q.TeamName)
		case "change-team":
			if a.match.ID != "" {
				return errPair
			}
			return a.session.ChangeTeam(q.Team)
		case "settings":
			return a.session.Configure(q.Settings)
		case "start":
			setup := a.session.Snapshot()
			if q.ReadyRevision != setup.ReadyRevision {
				return lobby.ErrStale
			}
			if !setup.CanStart {
				return errors.New("Die Aufstellung ist noch nicht startbereit.")
			}
			if err := m.o.Controller.CheckNetworkStart(ctx); err != nil {
				return err
			}
			if err := m.authorizeStart(ctx, a, v); err != nil {
				return m.failed(err)
			}
			if err := a.session.Start(); err != nil {
				return m.failed(err)
			}
			m.advance()
			return nil
		}
		return errors.New("Beende zuerst die Spielvorbereitung.")
	}
	switch q.Action {
	case "end-series":
		if r := m.state.Result; r == nil || r.MatchID != "" || !m.series.matches(*r) {
			return lobby.ErrStale
		}
		m.series = nil
		return nil
	case "again-group":
		r := m.state.Result
		next, err := r.groupOffer(q, v)
		if err != nil {
			return err
		}
		if err := m.lobby.Refresh(ctx); err != nil {
			return err
		}
		if !r.canReopen(m.lobby.Snapshot()) {
			return errGroupChanged
		}
		return m.handle(next)
	case "connect":
		if v.Connected || v.Connecting || v.Reconnecting {
			return errors.New("Trenne zuerst die bestehende Verbindung.")
		}
		if err := m.o.Controller.ReserveLobby(); err != nil {
			return err
		}
		if err := m.login(ctx, q); err != nil {
			_ = m.lobby.Disconnect(context.Background())
			m.o.Controller.ReleaseLobby()
			return err
		}
		m.state.Status = ""
		m.state.Result = nil
		m.series = nil
		return nil
	case "disconnect":
		if err := m.lobby.Disconnect(ctx); err != nil {
			return err
		}
		m.o.Controller.ReleaseLobby()
		// Cancelling a pending retry is not a request to discard the
		// finished round. A subsequent explicit leave dismisses it.
		if !v.Reconnecting {
			m.series = nil
			m.state.Result = nil
		}
		m.state.Status = ""
		return nil
	case "open-cup-room":
		// A tournament specifies only a meeting place. Never carry a
		// pairing, game offer, password or unfinished result into this action.
		want := Command{Action: "open-cup-room", Attempt: m.state.Attempt, Connection: v.Connection,
			Server: v.Server, Nickname: v.Nickname, SourceRoomID: v.RoomID, RoomID: q.RoomID, Room: q.Room}
		if q != want || m.state.Phase != "idle" || m.state.Result != nil || m.state.Setup != nil ||
			m.state.Offer != nil || m.state.Playing != nil || m.state.MatchID != "" {
			return lobby.ErrStale
		}
		return m.lobby.OpenNamedRoom(ctx, v, q.RoomID, q.Room)
	case "open":
		for _, r := range v.Rooms {
			if r.ID == q.RoomID && r.Name == q.Room && !r.Protected {
				return m.lobby.OpenRoom(ctx, q.RoomID)
			}
		}
		return lobby.ErrStale
	case "create":
		return m.lobby.CreateRoom(ctx, q.Room)
	case "leave":
		if q.RoomID != v.RoomID {
			return lobby.ErrStale
		}
		if err := m.lobby.LeaveRoom(ctx); err != nil {
			return err
		}
		m.series = nil
		return nil
	case "host", "join", "host-duel", "again":
		if q.Action == "again" {
			next, err := m.state.Result.duelOffer(q, v)
			if err != nil {
				return err
			}
			q = next
		} else if q.Action == "host-duel" {
			target, err := m.state.selectDuel(q, v)
			if err != nil {
				return err
			}
			q.duel = target // The first refresh runs under the preparation cancellation handle.
		} else if q.Peer != "" || q.duel != nil || q.PeerID != 0 && (q.PeerID < 0 || q.Action != "join" || q.MatchID == "") {
			// Only a portal guest may pin the displayed host's lobby ID.
			// Never downgrade a directed host request to an open game.
			return lobby.ErrStale
		}
		if !q.validTrioHint(v.Server) {
			return lobby.ErrStale
		}
		if q.GroupSize != 0 && (!q.validGroup() || !supportsAliasSelection(v.Server)) {
			return errPair
		}
		if q.Trio && (!q.validTrio() || !supportsAliasSelection(v.Server)) {
			return errPair
		}
		if q.MultiTeam && (q.MatchID != "" || q.Action == "join" && !supportsAliasSelection(v.Server)) {
			return errPair
		}
		if !v.Connected || v.RoomID == 0 || q.RoomID != v.RoomID {
			return lobby.ErrStale
		}
		m.state.Attempt++
		m.state.Phase = "preparing"
		m.state.Result = nil
		m.state.owner = ""
		if q.MatchID != "" {
			m.state.owner = v.Nickname
			m.series = nil
		}
		m.state.MatchID = q.MatchID
		m.state.Status = "Privates Spielprofil wird vorbereitet …"
		life, stop := context.WithCancel(m.ctx)
		m.mu.Lock()
		m.interrupt = &preparationInterrupt{attempt: m.state.Attempt, connection: v.Connection, stop: stop}
		m.mu.Unlock()
		m.emit()
		err := m.prepare(life, q, v)
		return m.finishPreparation(life, stop, err)
	case "dismiss":
		m.state.Result = nil
		m.state.owner = ""
		m.state.Status = ""
		return nil
	}
	return errors.New("Diese Aktion ist gerade nicht verfügbar.")
}

// Retire the interrupt before committing the setup. A cancel that won
// the lock is already reflected in life, even if prepare returned success.
func (m *Menu) finishPreparation(life context.Context, stop context.CancelFunc, err error) error {
	m.mu.Lock()
	m.interrupt = nil
	m.mu.Unlock()
	if life.Err() != nil && !errors.Is(err, roundpc.ErrProfileCleanup) {
		err = errors.New("Die Vorbereitung wurde abgebrochen.")
	}
	if err != nil {
		stop()
		return m.failed(err)
	}
	m.current.stop = stop
	m.state.Phase = "setup"
	return nil
}

func (m *Menu) failed(err error) error {
	// Both Prepare's partial copy and an already staged profile may fail
	// to close. Show only the fixed warning, never a joined filesystem path.
	if cleanup := m.discard(true); cleanup != nil || errors.Is(err, roundpc.ErrProfileCleanup) {
		err = roundpc.ErrProfileCleanup
	}
	m.state.Error = err.Error()
	return err
}
func (m *Menu) discard(restore bool) error {
	a := m.current
	m.current = nil
	m.state.Phase = "idle"
	m.state.Playing = nil
	m.state.Status = ""
	m.state.MatchID = ""
	m.state.owner = ""
	m.state.Offer = nil
	if a == nil {
		return nil
	}
	a.maps.clear()
	if a.stop != nil {
		a.stop()
	}
	if a.peer != nil {
		_ = a.peer.Close()
	}
	if a.waiting {
		_ = m.o.Controller.WithdrawWaiting(a.match.ID)
	}
	m.o.Controller.CancelSetup(a.match.ID)
	if a.match.ID != "" {
		m.o.Controller.NetworkPaired("")
	}
	if restore {
		m.unpublish(a)
	}
	if a.profile != nil && a.profile.Close() != nil {
		return roundpc.ErrProfileCleanup
	}
	return nil
}
func (m *Menu) unpublish(a *attempt) bool {
	if v := m.lobby.Snapshot(); a.hosting && v.Published != nil && *v.Published == a.offer {
		ctx, cancel := context.WithTimeout(m.ctx, 20*time.Second)
		defer cancel()
		if err := m.lobby.WithdrawGame(ctx); err != nil {
			m.state.Error = err.Error()
			return false
		}
		return true
	}
	return false
}
func (m *Menu) placesPath() string { return filepath.Join(m.o.StateDir, "network-rooms.json") }
