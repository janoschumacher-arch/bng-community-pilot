package netmenu

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"bngpilot/pc-helper/internal/clientapp"
	"bngpilot/pc-helper/internal/lobby"
	"bngpilot/pc-helper/internal/watch"
)

// The free lobby does not need a portal or a stored login. Any portal call
// through this empty adapter would fail the test.
type noLoginPortal struct{ clientapp.Portal }
type noLoginStore struct{ clientapp.SessionStore }
type noGameProcesses struct{}

func (noGameProcesses) Running(context.Context) ([]watch.Process, error) { return nil, nil }

func loginMenu(t *testing.T, pause <-chan struct{}, dial func(context.Context, string, string) (net.Conn, error)) (*Menu, <-chan Snapshot) {
	t.Helper()
	dir := t.TempDir()
	c, err := clientapp.New(context.Background(), clientapp.Options{
		Portal:    "http://127.0.0.1:8788",
		Store:     noLoginStore{},
		NewPortal: func(string) (clientapp.Portal, error) { return noLoginPortal{}, nil },
		Runtime:   clientapp.RuntimeOptions{StateDir: dir, Processes: noGameProcesses{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	views := make(chan Snapshot, 32)
	m := New(Options{StateDir: dir, Controller: c, dial: dial, Publish: func(s Snapshot) {
		views <- s
		if pause != nil && s.Lobby.Connecting {
			<-pause
		}
	}})
	t.Cleanup(m.Close)
	return m, views
}

func loginView(t *testing.T, views <-chan Snapshot, want func(Snapshot) bool) Snapshot {
	t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for {
		select {
		case s := <-views:
			if want(s) {
				return s
			}
		case <-timer.C:
			t.Fatal("missing login update")
		}
	}
}

func beginLogin(m *Menu) <-chan Snapshot {
	done := make(chan Snapshot, 1)
	go func() {
		done <- m.Do(Command{Action: "connect", Connection: m.Snapshot().Lobby.Connection,
			Server: lobby.FragNet, Nickname: "LocalA", Room: "Freispiel"})
	}()
	return done
}

func checkLoginLock(t *testing.T, m *Menu, held bool) {
	t.Helper()
	// CheckNetworkStart reads the same interlock as the classic launcher
	// and uses a fake process list. Never invoke a launcher in this test.
	err := m.o.Controller.CheckNetworkStart(context.Background())
	if (err == nil) != held || !held && err.Error() != "Die Lobby wurde getrennt." {
		t.Fatalf("unexpected launch lock, want held=%t, got %v", held, err)
	}
}

func TestLoginProgressAndAbortWhileDialing(t *testing.T) {
	stopping, release := make(chan struct{}), make(chan struct{})
	m, views := loginMenu(t, nil, func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		close(stopping)
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
		return nil, ctx.Err()
	})
	done := beginLogin(m)
	v := loginView(t, views, func(s Snapshot) bool { return s.Lobby.Connecting })
	if v.Lobby.Connection != 1 || v.Lobby.Connected || v.Lobby.Reconnecting || v.Lobby.Nickname != "LocalA" ||
		v.Lobby.Server != lobby.FragNet || v.Phase != "idle" || v.MatchID != "" {
		t.Fatal("wrong login progress")
	}
	checkLoginLock(t, m, true)
	for _, cmd := range []Command{
		{Action: "cancel-connect", Connection: 0},
		{Action: "cancel-connect", Connection: 1, Attempt: 1},
		{Action: "disconnect", Connection: 1},
		{Action: "connect", Connection: 1},
	} {
		if s := m.Do(cmd); s.Error == "" || !s.Lobby.Connecting {
			t.Fatal("accepted a conflicting command", cmd)
		}
	}
	m.Do(Command{Action: "cancel-connect", Connection: 1})
	select {
	case <-stopping:
	case <-time.After(2 * time.Second):
		t.Fatal("dial was not interrupted")
	}
	checkLoginLock(t, m, true)
	close(release)
	s := <-done
	if !strings.Contains(s.Error, "abgebrochen") || s.Lobby.Connected || s.Lobby.Connecting || s.Lobby.Reconnecting {
		t.Fatal("no confirmed cancellation", s.Error)
	}
	checkLoginLock(t, m, false)
}

func loginWords(values ...uint32) []byte {
	var b []byte
	for _, v := range values {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	return b
}

func loginExchange(t *testing.T, peer net.Conn, code uint32, size int, reply []byte) {
	t.Helper()
	b := make([]byte, size)
	if _, err := io.ReadFull(peer, b); err != nil || binary.LittleEndian.Uint32(b) != code {
		t.Fatalf("missing lobby request %d: %v", code, err)
	}
	if reply != nil {
		if _, err := peer.Write(reply); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoginAbortCrossesSuccessfulReply(t *testing.T) {
	// Pause publication of the connecting view while the lobby socket
	// completes successfully. A cancellation still accepted by that view
	// must close the established session before releasing the launch lock.
	client, peer := net.Pipe()
	defer peer.Close()
	if err := peer.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	pause := make(chan struct{}, 1)
	defer close(pause)
	m, views := loginMenu(t, pause, func(context.Context, string, string) (net.Conn, error) { return client, nil })
	done := beginLogin(m)
	v := loginView(t, views, func(s Snapshot) bool { return s.Lobby.Connecting })
	loginExchange(t, peer, 600, 90, loginWords(601, 130, 5, 0))
	loginExchange(t, peer, 200, 12, loginWords(351, 0))
	deadline := time.Now().Add(2 * time.Second)
	for !m.lobby.Snapshot().Connected {
		if time.Now().After(deadline) {
			t.Fatal("login did not finish")
		}
		time.Sleep(time.Millisecond)
	}
	m.Do(Command{Action: "cancel-connect", Connection: v.Lobby.Connection})
	checkLoginLock(t, m, true)
	pause <- struct{}{}
	if s := <-done; !strings.Contains(s.Error, "abgebrochen") || s.Lobby.Connected {
		t.Fatal("accepted abort left a live login")
	}
	if _, err := peer.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("established session still open", err)
	}
	checkLoginLock(t, m, false)
}

func TestLoginAbortAtRoomListAndReconnect(t *testing.T) {
	type dial struct {
		net.Conn
		at time.Time
	}
	peers := make(chan dial, 3)
	m, views := loginMenu(t, nil, func(context.Context, string, string) (net.Conn, error) {
		at := time.Now()
		client, peer := net.Pipe()
		peers <- dial{peer, at}
		return client, nil
	})
	start := func(n uint64) (net.Conn, <-chan Snapshot) {
		t.Helper()
		done := beginLogin(m)
		loginView(t, views, func(s Snapshot) bool { return s.Lobby.Connecting && s.Lobby.Connection == n })
		peer := (<-peers).Conn
		t.Cleanup(func() { peer.Close() })
		if err := peer.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		loginExchange(t, peer, 600, 90, loginWords(601, 130, 5, 0))
		return peer, done
	}
	first, done := start(1)
	loginExchange(t, first, 200, 12, nil)
	m.Do(Command{Action: "cancel-connect", Connection: 1})
	if _, err := first.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("login socket still open", err)
	}
	if s := <-done; !strings.Contains(s.Error, "abgebrochen") || s.Lobby.RoomID != 0 || len(s.Places.Recent) != 0 {
		t.Fatal("aborted login retained a room")
	}
	checkLoginLock(t, m, false)
	second, done := start(2)
	if s := m.Do(Command{Action: "cancel-connect", Connection: 1}); s.Error != lobby.ErrStale.Error() {
		t.Fatal("previous abort applied to new connection")
	}
	// Explicitly public room row with a fixed name and 50-byte descriptor.
	room := append(loginWords(350, 2|256|512, 20), make([]byte, 20+50)...)
	copy(room[12:], "Freispiel")
	room[12+20+12] = 1
	loginExchange(t, second, 200, 12, append(room, loginWords(351, 0)...))
	loginExchange(t, second, 800, 16, loginWords(801, 128, 0))
	loginExchange(t, second, 400, 16, loginWords(351, 0))
	loginExchange(t, second, 500, 16, loginWords(351, 0))
	if s := <-done; s.Error != "" || !s.Lobby.Connected || s.Lobby.RoomID != 20 {
		t.Fatal("retry failed", s.Error)
	}
	loginView(t, views, func(s Snapshot) bool { return len(s.Places.Recent) == 1 && s.Places.Recent[0].Room == "Freispiel" })
	if s := m.Do(Command{Action: "cancel-connect", Connection: 2}); s.Error != lobby.ErrStale.Error() || !s.Lobby.Connected {
		t.Fatal("delayed abort disconnected a completed login")
	}
	checkLoginLock(t, m, true)
	beforeDrop := time.Now()
	second.Close()
	pending := loginView(t, views, func(s Snapshot) bool { return s.Lobby.Reconnecting && !s.Lobby.Connecting })
	observed := time.Now()
	// RetryAt is a wall-clock display value rounded up to milliseconds.
	// Convert the remaining duration once. Compare monotonic timestamps
	// across the wait, just as the guard does, and sample the dial itself
	// so a delayed receiver cannot hide a premature reconnect.
	remaining := time.UnixMilli(pending.Lobby.Guard[pending.Lobby.Server].RetryAt).Sub(observed)
	if remaining <= 0 || remaining > 12*time.Second+time.Millisecond {
		t.Fatal("unexpected retry window", remaining)
	}
	var third dial
	select {
	case third = <-peers:
		if third.at.Sub(beforeDrop) < 10*time.Second || third.at.Sub(observed) < remaining-time.Millisecond {
			t.Fatalf("early reconnect: %v since drop, waited %v for %v remaining",
				third.at.Sub(beforeDrop), third.at.Sub(observed), remaining)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("no automatic reconnect after cooldown")
	}
	defer third.Close()
	retry := loginView(t, views, func(s Snapshot) bool { return s.Lobby.Reconnecting && s.Lobby.Connecting })
	if retry.Lobby.Guard[retry.Lobby.Server].RetryAt != 0 {
		t.Fatal("reconnect started while the guard still indicated a cooldown")
	}
	if s := m.Do(Command{Action: "cancel-connect", Connection: retry.Lobby.Connection}); s.Error != lobby.ErrStale.Error() {
		t.Fatal("login abort affected automatic reconnect")
	}
	checkLoginLock(t, m, true)
	if s := m.Do(Command{Action: "disconnect", Connection: retry.Lobby.Connection}); s.Error != "" || s.Lobby.Reconnecting {
		t.Fatal("manual disconnect did not stop automatic reconnect", s.Error)
	}
	checkLoginLock(t, m, false)
}

func TestCancelGuardPreservesFinishedResult(t *testing.T) {
	controller := &clientapp.Controller{}
	client, peer := net.Pipe()
	defer peer.Close()
	c := lobby.New(lobby.Options{DialContext: func(context.Context, string, string) (net.Conn, error) { return client, nil }})
	defer c.Close()
	ctx := context.Background()
	ready := make(chan error, 1)
	go func() { ready <- c.Connect(ctx, lobby.FragNet, "LocalA") }()
	if err := peer.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	loginExchange(t, peer, 600, 90, loginWords(601, 130, 5, 0))
	loginExchange(t, peer, 200, 12, loginWords(351, 0))
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	peer.Close()
	deadline := time.Now().Add(2 * time.Second)
	for !c.Snapshot().Reconnecting {
		if time.Now().After(deadline) {
			t.Fatal("no countdown")
		}
		time.Sleep(time.Millisecond)
	}
	// Drive the actor synchronously with no active session or game.
	r := &Result{Host: "LocalA", Guest: "LocalB", Winner: "LocalB", LobbyServer: lobby.FragNet, room: "Test"}
	m := &Menu{o: Options{Controller: controller}, ctx: ctx, lobby: c, state: Snapshot{Result: r, Phase: "idle"}, series: &FreeSeries{}}
	cmd := Command{Action: "disconnect", Connection: c.Snapshot().Connection}
	if err := m.handle(cmd); err != nil {
		t.Fatal(err)
	}
	if c.Snapshot().Reconnecting || m.state.Result != r || m.series == nil || c.Snapshot().Guard[r.LobbyServer].RetryAt == 0 {
		t.Fatal("cancelling the retry cleared the result, series or cooldown")
	}
	cmd.Action = "dismiss"
	if err := m.handle(cmd); err != nil || m.state.Result != nil {
		t.Fatal("cannot dismiss result", err)
	}
}
