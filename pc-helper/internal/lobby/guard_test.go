package lobby

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCommunityServerSelection(t *testing.T) {
	for _, invalid := range []string{"", "localhost", "127.0.0.1:17129", "FRAG_NET:17000", "https://example.invalid"} {
		if address(invalid) != "" {
			t.Fatalf("unrecognised selection resolved: %q", invalid)
		}
	}
	if address(FragNet) != "master.frag-net.com:17000" || address(Networks333) != "worms2.333networks.com:17000" {
		t.Fatal("unexpected game server mapping")
	}
}

func TestGuardShortSessionsStop(t *testing.T) {
	for _, server := range []string{FragNet, Networks333} {
		t.Run(server, func(t *testing.T) {
			var n atomic.Int32
			peers := make(chan net.Conn, 4)
			c := New(Options{DialContext: func(_ context.Context, network, addr string) (net.Conn, error) {
				if network != "tcp" || addr != address(server) || n.Add(1) > 3 {
					return nil, errors.New("unexpected dial")
				}
				a, b := net.Pipe()
				peers <- b
				return a, nil
			}})
			defer c.Close()
			// Only scale the test timers, never the attempt and stability limits.
			c.times.retryDelay = 20 * time.Millisecond
			ready := callAsync(func() error { return c.Connect(context.Background(), server, "Test") })
			var previous time.Time
			for i := 1; i <= 3; i++ {
				var p net.Conn
				select {
				case p = <-peers:
				case <-time.After(2 * time.Second):
					t.Fatal("missing login", i)
				}
				if i > 1 && time.Since(previous) < time.Duration(i-1)*c.times.retryDelay {
					t.Fatal("short login reset the retry interval", i)
				}
				must(t, p.SetDeadline(time.Now().Add(2*time.Second)))
				expect(t, p, login, words(login+1, v1|errorFlag, 7, 0))
				expect(t, p, listRooms, rows(row(20, "Raum", false)))
				if i == 1 {
					must(t, <-ready)
				}
				waitState(t, c, func(s Snapshot) bool { return s.Connected && int(s.Connection) == i })
				previous = time.Now()
				must(t, p.Close())
			}
			v := waitState(t, c, func(s Snapshot) bool { return !s.Connected && !s.Connecting && !s.Reconnecting })
			g := v.Guard[server]
			if n.Load() != 3 || g.Failures != 3 || g.Code != "eof" || g.RetryAt <= previous.UnixMilli() {
				t.Fatal("missing guard", g, n.Load())
			}
			delete(v.Guard, server)
			if c.Snapshot().Guard[server] != g {
				t.Fatal("snapshot shares the diagnostic record")
			}
			must(t, c.Disconnect(context.Background()))
			if c.Snapshot().Guard[server] != g {
				t.Fatal("disconnect erased the pause")
			}
		})
	}
}

func TestGuardManualAttemptsAndPrivacy(t *testing.T) {
	var attempts atomic.Int32
	c := New(Options{DialContext: func(context.Context, string, string) (net.Conn, error) {
		attempts.Add(1)
		return nil, errors.New("sensitive remote message")
	}})
	defer c.Close()
	at := trafficTestClock(c)
	ctx := context.Background()
	start := c.times.now()
	for _, server := range []string{FragNet, Networks333} {
		if err := c.Connect(ctx, server, "PrivateName"); err != errConnection {
			t.Fatal(err)
		}
		must(t, c.Disconnect(ctx))
		for i := 0; i < 20; i++ {
			if err := c.Connect(ctx, server, "OtherName"); err != errCooling {
				t.Fatal(err)
			}
		}
		v := c.Snapshot().Guard
		g := v[server]
		delay := g.RetryAt - start.UnixMilli()
		if delay < 10000 || delay > 12001 || g.Failures != 1 {
			t.Fatal(g)
		}
		b, err := json.Marshal(v)
		must(t, err)
		for _, secret := range []string{"sensitive", "PrivateName", "OtherName", address(server)} {
			if strings.Contains(string(b), secret) {
				t.Fatal("private data in guard diagnostic")
			}
		}
	}
	if attempts.Load() != 2 {
		t.Fatal(attempts.Load())
	}
	at(12 * time.Second)
	if err := c.Connect(ctx, FragNet, "Test"); err != errConnection || attempts.Load() != 3 {
		t.Fatal("did not resume", err)
	}
	if g := c.Snapshot().Guard[FragNet]; g.Failures != 2 || g.RetryAt < start.UnixMilli()+32000 {
		t.Fatal("pause not doubled", g)
	}
}

func TestGuardRollingAdmission(t *testing.T) {
	var g loginGuard
	start := time.Now()
	for i := 0; i < 16; i++ {
		now := start.Add(time.Duration(i/6) * time.Minute)
		if !g.admit(now) {
			t.Fatalf("early throttle %d", i)
		}
		if (i+1)%6 == 0 && g.admit(now.Add(time.Minute-time.Nanosecond)) {
			t.Fatal("minute limit")
		}
	}
	if g.admit(start.Add(time.Hour-time.Nanosecond)) || !g.admit(start.Add(time.Hour)) {
		t.Fatal("hour boundary")
	}
}

func TestGuardWithdrawAlwaysReleasesOwner(t *testing.T) {
	c, peer, attempts := scripted(t)
	trafficTestClock(c)
	// Five actual admissions plus the current connection close the window.
	for i := 1; i < maxStartsPerMinute; i++ {
		if !c.guards[0].admit(c.times.now()) {
			t.Fatal("unexpected throttle")
		}
	}
	openScripted(t, c, peer)
	ctx := context.Background()
	done := callAsync(func() error { _, err := c.PublishGame(ctx, "Probe", true); return err })
	expect(t, peer, createGame, words(createGame+1, v1|errorFlag, 66, 0))
	expect(t, peer, joinRoom, words(joinRoom+1, errorFlag, 0))
	must(t, <-done)
	if err := c.WithdrawGame(ctx); err != errCooling {
		t.Fatal(err)
	}
	if _, err := peer.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("offer socket not closed", err)
	}
	v := c.Snapshot()
	if attempts.Load() != 1 || v.Connected || v.Reconnecting || v.Published != nil || v.Guard[FragNet].Code != "limit" {
		t.Fatal("withdrawal bypassed limit or retained offer")
	}
}

func TestGuardBackoffAndStability(t *testing.T) {
	c := New(Options{})
	at := trafficTestClock(c)
	s := &session{client: c, state: Snapshot{Server: FragNet}}
	for _, d := range []int{10, 20, 40, 80, 160, 300, 300} {
		minDelay := time.Duration(d) * time.Second
		got := s.noteFailure(context.DeadlineExceeded)
		if got < minDelay || got >= minDelay+minDelay/5 || s.guard().code != "timeout" {
			t.Fatal(got)
		}
	}
	s.retries, s.recovering = 2, true
	s.noteLists()
	at(90 * time.Second)
	s.noteLists()
	s.drop()
	at(91 * time.Second)
	s.noteLists()
	at(181 * time.Second)
	s.noteLists()
	if s.guard().failures == 0 {
		t.Fatal("stability carried over a disconnect")
	}
	at(282 * time.Second)
	s.noteLists()
	for _, d := range []int{330, 380, 430, 461} {
		at(time.Duration(d) * time.Second)
		s.noteLists()
		if s.guard().failures == 0 {
			t.Fatal("gap exceeded 100 seconds and did not restart stability timer")
		}
	}
	at(462 * time.Second)
	s.noteLists()
	if s.retries != 0 || s.recovering || s.guard().failures != 0 || s.guard().code != "" {
		t.Fatal("stable session did not recover")
	}
}

func TestGuardRefreshBudget(t *testing.T) {
	c, peer, _ := scripted(t)
	at := trafficTestClock(c)
	openScripted(t, c, peer)
	poll := func() {
		t.Helper()
		done := callAsync(func() error { return c.RefreshManual(context.Background()) })
		expect(t, peer, listRooms, rows(row(20, "Raum", false)))
		expect(t, peer, listUsers, rows())
		expect(t, peer, listGames, rows())
		must(t, <-done)
	}
	poll()
	poll()
	trafficRefused(t, c, c.RefreshManual(context.Background()), tooManyActions)
	at(5 * time.Second)
	poll()
	s := &session{client: c, lastAuto: c.times.now(), dirty: true}
	at(8*time.Second - time.Nanosecond)
	if s.autoRefreshDue() {
		t.Fatal("unbounded structural polling")
	}
	at(8 * time.Second)
	if !s.autoRefreshDue() {
		t.Fatal("missing coalesced refresh")
	}
}

func TestGuardRefusalStopsAutoLogin(t *testing.T) {
	c, old, next, n := reconnectPipe(t, 2)
	openScripted(t, c, old)
	must(t, old.Close())
	expect(t, next, login, words(login+1, v1|errorFlag, 0, 2))
	v := waitState(t, c, func(v Snapshot) bool { return !v.Connected && !v.Reconnecting && !v.Connecting })
	if v.Guard[FragNet].Code != "refused" || n.Load() != 2 {
		t.Fatal(v.Guard, n.Load())
	}
}
