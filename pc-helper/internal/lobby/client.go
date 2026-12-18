// Package lobby implements the Worms 2 TCP lobby. It never opens an HTTP
// session, enters a match or sends credentials to the community servers.
package lobby

import (
	"context"
	"errors"
	"maps"
	"net"
	"sync"
	"time"
)

const (
	FragNet     = "FRAG_NET"
	Networks333 = "NETWORKS_333"
)

func address(server string) string {
	switch server {
	case FragNet:
		return "master.frag-net.com:17000"
	case Networks333:
		return "worms2.333networks.com:17000"
	}
	return ""
}

// Options supplies the local integration points. OnSnapshot is called in
// revision order. It can read Snapshot, but must not block or send commands
// synchronously. DialContext lets tests substitute a loopback connection.
type Options struct {
	OnSnapshot  func(Snapshot)
	DialContext func(ctx context.Context, network, address string) (net.Conn, error)
}

type Snapshot struct {
	Revision     uint64                 `json:"revision"`
	Connection   uint64                 `json:"connection"`
	Server       string                 `json:"server"`
	Nickname     string                 `json:"nickname"`
	Nation       int                    `json:"nation"`
	Connected    bool                   `json:"connected"`
	Connecting   bool                   `json:"connecting"`
	Reconnecting bool                   `json:"reconnecting"`
	Guard        map[string]GuardStatus `json:"guard,omitempty"`
	RoomID       int                    `json:"roomId"`
	RoomName     string                 `json:"roomName"`
	Rooms        []Entry                `json:"rooms"`
	Players      []Entry                `json:"players"`
	Games        []Entry                `json:"games"`
	Chat         []ChatMessage          `json:"chat"`
	ChatReceived uint64                 `json:"chatReceived"`
	Private      []PrivateMessage       `json:"directMessages,omitempty"`
	Published    *GameOffer             `json:"published"`
	Error        string                 `json:"error"`
}

type Entry struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Nation    int    `json:"nation"`
	Protected bool   `json:"protected"`
	// Room-only detail. Protected remains true for unknown access so older
	// callers and saved-room reconnects cannot treat it as permission.
	UnknownAccess bool `json:"unknownAccess,omitempty"`
}

type ChatMessage struct {
	Sender string `json:"sender"`
	Text   string `json:"text"`
}

// Private messages stay in RAM and are never part of the room chat feed.
type PrivateMessage struct {
	PeerID   int    `json:"peerId"`
	Peer     string `json:"peer"`
	Text     string `json:"text"`
	Outgoing bool   `json:"outgoing"`
	Seq      uint64 `json:"seq"`
}

// A GameOffer is only valid for this connection and room. Its RelayName is
// the endpoint alias, which can differ from the title shown in the table.
type GameOffer struct {
	Connection uint64 `json:"connection"`
	Server     string `json:"server"`
	RoomID     int    `json:"roomId"`
	GameID     int    `json:"gameId"`
	Name       string `json:"name"`
	Protected  bool   `json:"protected"`
	RelayName  string `json:"relayName"`
}

func (s Snapshot) clone() Snapshot {
	s.Guard = maps.Clone(s.Guard)
	s.Rooms = append([]Entry{}, s.Rooms...)
	s.Players = append([]Entry{}, s.Players...)
	s.Games = append([]Entry{}, s.Games...)
	s.Chat = append([]ChatMessage{}, s.Chat...)
	s.Private = append([]PrivateMessage{}, s.Private...)
	if s.Published != nil {
		g := *s.Published
		s.Published = &g
	}
	return s
}

type timings struct {
	timeout, keepAlive, tick, retryDelay time.Duration
	now                                  func() time.Time
	wallNow                              func() time.Time
}

type Client struct {
	opts    Options
	times   timings
	change  sync.Mutex // stops and joins the old connection before the next login
	closed  bool
	mu      sync.RWMutex
	session *session
	state   Snapshot
	// Owned by the single session actor. Connect, Disconnect and Close
	// wait for it before admitting another actor or publishing a final view.
	guards  [2]loginGuard
	traffic [2]trafficLimits
}

func New(opts Options) *Client {
	if opts.DialContext == nil {
		dialer := net.Dialer{KeepAlive: 30 * time.Second}
		opts.DialContext = dialer.DialContext
	}
	return &Client{opts: opts, times: timings{
		timeout: 8 * time.Second, keepAlive: 45 * time.Second, tick: time.Second, retryDelay: 10 * time.Second,
		now:     time.Now,
		wallNow: func() time.Time { return time.Now().Round(0) },
	}}
}

func (c *Client) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.state.clone()
}

// publish has a single writer. State, callback and caller each own their data.
func (c *Client) publish(s Snapshot) {
	s.Guard = c.guardView()
	c.mu.Lock()
	s.Revision = c.state.Revision + 1
	c.state = s.clone()
	c.mu.Unlock()
	if c.opts.OnSnapshot != nil {
		c.opts.OnSnapshot(s.clone())
	}
}

var (
	ErrClosed       = errors.New("Der Lobbyclient ist beendet.")
	ErrDisconnected = errors.New("Verbinde dich zuerst mit einem Lobbyserver.")
	ErrStale        = errors.New("Die Auswahl ist nicht mehr aktuell. Wähle sie erneut.")
)

// Connect replaces a previous login, restoring an optional unprotected room
// by exact name. ctx controls only this login, not the connected session.
func (c *Client) Connect(ctx context.Context, server, nickname string, restoreRoom ...string) error {
	return c.ConnectNation(ctx, server, nickname, 0, restoreRoom...)
}

// ConnectNation keeps the selected flag for all announcements and reconnects.
// Zero preserves the original lobby packets.
func (c *Client) ConnectNation(ctx context.Context, server, nickname string, nation int, restoreRoom ...string) error {
	if address(server) == "" {
		return errors.New("Wähle Frag-Net oder 333networks.")
	}
	if !ValidNation(nation) {
		return errors.New("Wähle ein verfügbares Land oder die Standardeinstellung.")
	}
	nickname = trim(nickname)
	if !validName(nickname) {
		return errors.New("Benutze einen Spielernamen mit 1–19 westeuropäischen Zeichen.")
	}
	var room string
	if len(restoreRoom) > 0 {
		room = restoreRoom[0]
	}
	if len(restoreRoom) > 1 || (room != "" && !validName(room)) {
		return errors.New("Der gewünschte Raumname ist ungültig.")
	}
	c.change.Lock()
	if c.closed {
		c.change.Unlock()
		return ErrClosed
	}
	if err := ctx.Err(); err != nil {
		c.change.Unlock()
		return err
	}
	c.stop()
	life, cancel := context.WithCancel(context.Background())
	s := &session{client: c, life: life, cancel: cancel, done: make(chan struct{}), commands: make(chan command),
		state: Snapshot{Server: server, Nickname: nickname, Nation: nation, Connection: c.Snapshot().Connection}, restore: room}
	c.mu.Lock()
	c.session = s
	c.mu.Unlock()
	ready := make(chan error, 1)
	go s.run(ctx, ready)
	c.change.Unlock()
	return <-ready
}

func (c *Client) stop() {
	c.mu.Lock()
	s := c.session
	c.session = nil
	c.mu.Unlock()
	if s != nil {
		s.cancel()
		<-s.done
	}
}

// Disconnect is reusable. All commands and queued updates for the old login
// have finished when it returns.
func (c *Client) Disconnect(ctx context.Context) error {
	c.change.Lock()
	defer c.change.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	c.stop()
	if state := c.Snapshot(); state.Server != "" {
		c.publish(Snapshot{Connection: state.Connection})
	}
	return nil
}

func (c *Client) Close() {
	c.change.Lock()
	defer c.change.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	c.stop()
	if state := c.Snapshot(); state.Server != "" {
		c.publish(Snapshot{Connection: state.Connection})
	}
}

type command struct {
	ctx     context.Context
	current Snapshot
	action  func(context.Context, *session) error
	done    chan error
}

func (c *Client) do(ctx context.Context, action func(context.Context, *session) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.RLock()
	s, view := c.session, c.state
	c.mu.RUnlock()
	if s == nil || !view.Connected {
		return ErrDisconnected
	}
	cmd := command{ctx: ctx, current: view, action: action, done: make(chan error, 1)}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.life.Done():
		return ErrDisconnected
	case <-s.done:
		return ErrDisconnected
	case s.commands <- cmd:
		// An accepted command owns its result until done. Cancellation also
		// aborts the active exchange, so a caller never races a late write.
		return <-cmd.done
	}
}

func (c *Client) Refresh(ctx context.Context) error {
	return c.refreshLists(ctx, false)
}

// RefreshManual budgets the button separately from the mandatory identity
// checks before a join, a duel or a rematch. Never substitute stale lists.
func (c *Client) RefreshManual(ctx context.Context) error {
	return c.refreshLists(ctx, true)
}

func (c *Client) refreshLists(ctx context.Context, manual bool) error {
	requested := time.Now()
	return c.do(ctx, func(ctx context.Context, s *session) error {
		if !s.dirty && s.refreshed.After(requested) {
			return nil
		}
		if manual && !takeTrafficSlot(s.traffic().refresh[:], c.times.now(), 5*time.Second) {
			return tooManyActions
		}
		return s.refresh(ctx)
	})
}

func (c *Client) OpenRoom(ctx context.Context, id int) error {
	view := c.Snapshot()
	return c.do(ctx, func(ctx context.Context, s *session) error {
		if view.Connection != s.state.Connection || view.RoomID != s.state.RoomID {
			return ErrStale
		}
		return s.openRoom(ctx, id, view.Rooms, "")
	})
}

// OpenNamedRoom follows a portal destination on the current connection.
// Unlike a manual ID selection, even a second locked namesake invalidates it.
func (c *Client) OpenNamedRoom(ctx context.Context, view Snapshot, id int, name string) error {
	if id <= 0 || id == view.RoomID || !validName(name) || !view.Connected || view.Connecting ||
		view.Reconnecting || view.Connection == 0 || view.Published != nil {
		return ErrStale
	}
	target, problem := roomByName(view.Rooms, name)
	if problem != "" || target.ID != id {
		return ErrStale
	}
	return c.do(ctx, func(ctx context.Context, s *session) error {
		v := s.state
		if v.Connection != view.Connection || v.Server != view.Server || v.Nickname != view.Nickname ||
			v.RoomID != view.RoomID || v.RoomName != view.RoomName || !v.Connected || v.Connecting || v.Reconnecting {
			return ErrStale
		}
		return s.openRoom(ctx, id, v.Rooms, name)
	})
}

func (c *Client) CreateRoom(ctx context.Context, name string) error {
	return c.do(ctx, func(ctx context.Context, s *session) error { return s.createRoom(ctx, trim(name)) })
}

func (c *Client) LeaveRoom(ctx context.Context) error {
	return c.do(ctx, func(ctx context.Context, s *session) error {
		if s.state.Published == nil {
			if err := s.reserveRoomAction(); err != nil {
				return err
			}
		}
		if err := s.leave(ctx); err != nil {
			return err
		}
		return s.refresh(ctx)
	})
}

func (c *Client) SendChat(ctx context.Context, text string) error {
	return c.do(ctx, func(ctx context.Context, s *session) error { return s.sendChat(ctx, trim(text)) })
}

// PublishGame must only be called once the host accepts pregame connections.
func (c *Client) PublishGame(ctx context.Context, name string, protected bool) (GameOffer, error) {
	var offer GameOffer
	err := c.do(ctx, func(ctx context.Context, s *session) error {
		o, err := s.publishGame(ctx, trim(name), protected)
		offer = o
		return err
	})
	if err != nil {
		return GameOffer{}, err
	}
	return offer, nil
}

// ResolveGame rechecks the current entry before asking the server for its
// relay alias. The caller must compare the result to their selected offer.
func (c *Client) ResolveGame(ctx context.Context, id int) (GameOffer, error) {
	view := c.Snapshot()
	var offer GameOffer
	err := c.do(ctx, func(ctx context.Context, s *session) error {
		if view.Connection != s.state.Connection || view.RoomID != s.state.RoomID {
			return ErrStale
		}
		o, err := s.resolveGame(ctx, id, view.Games)
		offer = o
		return err
	})
	if err != nil {
		return GameOffer{}, err
	}
	return offer, nil
}

// WithdrawGame closes the owning socket (the protocol's withdrawal) and
// logs back into the same lobby without republishing the game.
func (c *Client) WithdrawGame(ctx context.Context) error {
	return c.do(ctx, func(ctx context.Context, s *session) error {
		if s.state.Published == nil {
			return nil
		}
		s.drop()
		return s.connect(ctx, true)
	})
}
