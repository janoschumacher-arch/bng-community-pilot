package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"bngpilot/pc-helper/internal/lobby"
	"bngpilot/pc-helper/internal/netmenu"
	"bngpilot/pc-helper/internal/portal"
)

// The capability lives only in this process, separate from saved accounts,
// diagnostics, network profiles, game configuration and WebView storage.
type freeBoard struct {
	mu     sync.Mutex
	client *portal.Client
	key    string
	own    *portal.ReadyPlayer
	marked uint64

	// Closing must be able to interrupt a slow list read while mu is held.
	// A pending registration needs its reply to withdraw the private mark.
	closed     atomic.Bool
	cancelList atomic.Pointer[context.CancelFunc]

	// Only netmenu's serial publisher updates room and phase. Never wait
	// for an HTTP request on the lobby/game event loop.
	room    freeRoom
	phase   string
	changes atomic.Uint64
	stops   sync.WaitGroup
}

type freeRoom struct {
	server     string
	name       string
	connection uint64
	id         int
}

func (b *Bridge) observeFreePlay(s netmenu.Snapshot) {
	board := &b.free
	v := s.Lobby
	var room freeRoom
	if v.Connected && v.RoomID > 0 && v.RoomName == "JaJoBeJa" &&
		(v.Server == lobby.FragNet || v.Server == lobby.Networks333) {
		room = freeRoom{server: v.Server, name: v.RoomName, connection: v.Connection, id: v.RoomID}
	}
	departed := board.room
	// Both host and guest enter setup only after successful preparation.
	// A rejected command or cancelled preparation is not a game.
	game := board.phase != s.Phase && (s.Phase == "setup" || s.Phase == "starting" || s.Phase == "playing")
	board.room, board.phase = room, s.Phase
	if game {
		// Any successful game setup ends availability, even if it also
		// disconnects us from a different server in the same snapshot.
		departed = freeRoom{}
	} else if departed.id == 0 || departed == room {
		return
	}
	b.withdrawFreePlay(context.Background(), departed)
}

func (b *Bridge) withdrawFreePlay(ctx context.Context, departed freeRoom) {
	board := &b.free
	change := board.changes.Add(1)
	board.stops.Go(func() {
		status, attempted := board.stopBefore(ctx, change, departed)
		// One retry for a temporary outage. User actions remain available
		// during the pause. A fresh mark invalidates this attempt.
		if status == 503 {
			select {
			case <-time.After(time.Second):
				status, attempted = board.stopBefore(ctx, change, departed)
			case <-ctx.Done():
				return
			}
		}
		if !attempted || board.closed.Load() {
			return
		}
		b.mu.RLock()
		ui := b.ctx
		b.mu.RUnlock()
		if ui != nil {
			wailsruntime.EventsEmit(ui, "free:updated", status)
		}
	})
}

// After the network publisher has stopped, release this process's mark
// even if the player never joined a room or chose a different server.
func (b *Bridge) closeFreePlay() {
	board := &b.free
	if board.closed.Swap(true) {
		return
	}
	if cancel := board.cancelList.Load(); cancel != nil {
		(*cancel)()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	b.withdrawFreePlay(ctx, freeRoom{})
	done := make(chan struct{})
	go func() { board.stops.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (board *freeBoard) stopBefore(parent context.Context, change uint64, departed freeRoom) (int, bool) {
	board.mu.Lock()
	defer board.mu.Unlock()
	// Only the final withdrawal may retry once shutdown has taken over.
	if parent.Err() != nil || (board.closed.Load() && board.changes.Load() != change) {
		return 0, false
	}
	// A slow response to a mark already in flight belongs to the previous
	// state. Never cancel a newer mark or renewal from a delayed worker.
	board.expire()
	if board.key == "" || board.own == nil || board.marked >= change {
		return 0, false
	}
	// On a server switch the portal can already have assigned the new
	// meeting point. Check the actual reply under the lock on both attempts.
	if departed.id != 0 && (board.own.Server != departed.server || board.own.Room != departed.name) {
		return 0, false
	}
	ctx, cancel := context.WithTimeout(parent, 7*time.Second)
	defer cancel()
	status := board.stop(ctx)
	if status == 401 {
		// The server already lost or expired this entry.
		status = 0
	}
	return status, true
}

func (board *freeBoard) expire() {
	if board.own != nil {
		end, _ := time.Parse(time.RFC3339Nano, board.own.Until)
		if !end.After(time.Now()) {
			board.key, board.own = "", nil
		}
	}
}

func (board *freeBoard) stop(ctx context.Context) int {
	status := board.status(board.client.StopReady(ctx, board.key))
	if status == 0 {
		board.key, board.own = "", nil
	}
	return status
}

func (board *freeBoard) status(err error) int {
	if err == nil {
		return 0
	}
	var api *portal.APIError
	if errors.As(err, &api) {
		if api.Status == 401 {
			board.key, board.own = "", nil
		}
		return api.Status
	}
	return 503
}

type FreeView struct {
	Players []portal.ReadyPlayer `json:"players"`
	Own     *portal.ReadyPlayer  `json:"own"`
	Error   int                  `json:"error"`
}

func (b *Bridge) FreePlay(action string, prefs portal.ReadyPreferences) FreeView {
	board := &b.free
	board.mu.Lock()
	defer board.mu.Unlock()
	mark := board.changes.Load()
	if board.client == nil || board.closed.Load() {
		return FreeView{Error: 503}
	}
	board.expire()
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	var status int
	switch action {
	case "list":
	case "ready", "renew":
		if (action == "renew") != (board.key != "") {
			return FreeView{Own: board.own, Error: 401}
		}
		key, entry, err := board.client.SetReady(ctx, board.key, prefs)
		status = board.status(err)
		if status == 0 {
			board.key, board.own, board.marked = key, &entry, mark
		}
	case "stop":
		if board.key == "" {
			return FreeView{Error: 401}
		}
		status = board.stop(ctx)
	default:
		return FreeView{Own: board.own, Error: 400}
	}
	// Publish the cancellation handle before checking for shutdown so a
	// racing close either interrupts this read or prevents it entirely.
	board.cancelList.Store(&cancel)
	defer board.cancelList.Store(nil)
	if board.closed.Load() {
		return FreeView{Error: 503}
	}
	if status != 0 {
		return FreeView{Own: board.own, Error: status}
	}
	players, err := board.client.ReadyPlayers(ctx)
	if board.closed.Load() {
		return FreeView{Error: 503}
	}
	if err != nil {
		return FreeView{Own: board.own, Error: 503}
	}
	// A portal restart can also end a listing before its deadline.
	if own := board.own; own != nil {
		found := false
		for _, p := range players {
			if p.Source == "client" && p.Name == own.Name && p.Until == own.Until {
				found = true
				break
			}
		}
		if !found {
			board.key, board.own = "", nil
		}
	}
	return FreeView{Players: players, Own: board.own}
}
