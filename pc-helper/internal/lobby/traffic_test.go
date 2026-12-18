package lobby

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// Only advance the client's policy clock. Pipe deadlines remain real.
func trafficTestClock(c *Client) func(time.Duration) {
	base := time.Now()
	var offset atomic.Int64
	c.times.tick = time.Hour
	c.times.now = func() time.Time { return base.Add(time.Duration(offset.Load())) }
	return func(d time.Duration) { offset.Store(int64(d)) }
}

func trafficRefused(t *testing.T, c *Client, err error, want refusal) {
	t.Helper()
	s := c.Snapshot()
	if err != want || s.Error != want.Error() || !s.Connected || s.Reconnecting {
		t.Fatalf("expected local refusal %q, got %v, connected=%v, reconnecting=%v", want, err, s.Connected, s.Reconnecting)
	}
}

func TestTrafficSharedMessageWindow(t *testing.T) {
	c, peer, _ := scripted(t)
	at := trafficTestClock(c)
	openScripted(t, c, peer)
	ctx := context.Background()
	done := callAsync(func() error { return c.Refresh(ctx) })
	privateList(t, peer, row(31, "Mira", false))
	must(t, <-done)
	v := c.Snapshot()
	private := func() error { return c.SendPrivate(ctx, v.Connection, v.RoomID, 31, "Mira", "Hallo") }
	room := func() error { return c.SendChat(ctx, "Hallo") }
	for i := 0; i < 5; i++ {
		done = callAsync(room)
		expect(t, peer, chat, words(chat+1, errorFlag, 0))
		must(t, <-done)
		at(time.Second) // Only the first message expires at t=10.
	}
	done = callAsync(private)
	privateList(t, peer, row(31, "Mira", false))
	expect(t, peer, chat, words(chat+1, errorFlag, 0))
	must(t, <-done)
	at(10*time.Second - time.Nanosecond)
	// No peer is reading. Even a private preflight would block here.
	trafficRefused(t, c, private(), tooManyMessages)
	trafficRefused(t, c, room(), tooManyMessages)
	at(10 * time.Second)
	done = callAsync(private)
	privateList(t, peer) // The peer vanished during the required check.
	if !errors.Is(<-done, ErrStale) {
		t.Fatal("stale private recipient accepted")
	}
	trafficRefused(t, c, room(), tooManyMessages)
	if s := c.Snapshot(); len(s.Chat) != 5 || len(s.Private) != 1 {
		t.Fatal("refused message entered the conversation")
	}
	at(11 * time.Second)
	done = callAsync(room)
	expect(t, peer, chat, words(chat+1, errorFlag, 0))
	must(t, <-done)
}

func TestTrafficOffersAndGameLookups(t *testing.T) {
	c, peer, _ := scripted(t)
	at := trafficTestClock(c)
	openScripted(t, c, peer)
	ctx := context.Background()
	offer := func() error { _, err := c.PublishGame(ctx, "Partie", false); return err }
	lookup := func() error { _, err := c.ResolveGame(ctx, 28); return err }
	for range 3 {
		done := callAsync(offer)
		expect(t, peer, createGame, words(createGame+1, errorFlag, 1))
		if err := <-done; err == nil || err == tooManyOffers {
			t.Fatal("expected a server refusal", err)
		}
	}
	trafficRefused(t, c, offer(), tooManyOffers)
	checkLookup := func() {
		t.Helper()
		done := callAsync(lookup)
		expect(t, peer, listRooms, rows(row(20, "Raum", false)))
		expect(t, peer, listUsers, rows(row(5, "Jano", false)))
		expect(t, peer, listGames, rows(row(28, "Spiel", false)))
		expect(t, peer, connectGame, words(connectGame+1, errorFlag, 1))
		if err := <-done; err == nil || err == tooManyActions {
			t.Fatal("expected a server refusal", err)
		}
	}
	for range 6 {
		checkLookup()
	}
	at(15*time.Second - time.Nanosecond)
	trafficRefused(t, c, lookup(), tooManyActions)
	// A full game quota must not suppress chat.
	done := callAsync(func() error { return c.SendChat(ctx, "Hallo") })
	expect(t, peer, chat, words(chat+1, errorFlag, 0))
	must(t, <-done)
	at(15 * time.Second)
	checkLookup()
	at(30*time.Second - time.Nanosecond)
	trafficRefused(t, c, offer(), tooManyOffers)
	at(30 * time.Second)
	done = callAsync(offer)
	expect(t, peer, createGame, words(createGame+1, v1|errorFlag, 66, 0))
	expect(t, peer, joinRoom, words(joinRoom+1, errorFlag, 0))
	must(t, <-done)
}

func TestTrafficRoomSwitchAndServerScope(t *testing.T) {
	for _, target := range []string{FragNet, Networks333} {
		t.Run(target, func(t *testing.T) {
			c, peer, fresh, _ := reconnectPipe(t, 2)
			at := trafficTestClock(c)
			openScripted(t, c, peer)
			ctx := context.Background()
			list := rows(row(20, "Raum", false), row(21, "Training", false))
			for i := 0; i < 6; i++ {
				id := 20
				if i == 5 {
					id = 21 // The switch includes both leave and join.
				}
				done := callAsync(func() error { return c.OpenRoom(ctx, id) })
				if id == 21 {
					expect(t, peer, listRooms, list)
					expect(t, peer, leaveRoom, words(leaveRoom+1, errorFlag, 0))
					expect(t, peer, joinRoom, words(joinRoom+1, errorFlag, 0))
				}
				expect(t, peer, listRooms, list)
				expect(t, peer, listUsers, rows())
				expect(t, peer, listGames, rows())
				must(t, <-done)
			}
			trafficRefused(t, c, c.OpenRoom(ctx, 20), tooManyActions)
			trafficRefused(t, c, c.OpenNamedRoom(ctx, c.Snapshot(), 20, "Raum"), tooManyActions)
			trafficRefused(t, c, c.LeaveRoom(ctx), tooManyActions)
			must(t, c.Disconnect(ctx))
			at(5 * time.Second)
			// Restoration must remain possible even on the exhausted server.
			done := callAsync(func() error { return c.Connect(ctx, target, "Test", "Training") })
			expect(t, fresh, login, words(login+1, v1|errorFlag, 7, 0))
			expect(t, fresh, listRooms, list)
			expect(t, fresh, joinRoom, words(joinRoom+1, errorFlag, 0))
			expect(t, fresh, listUsers, rows())
			expect(t, fresh, listGames, rows())
			must(t, <-done)
			if target == FragNet {
				at(15*time.Second - time.Nanosecond)
				trafficRefused(t, c, c.LeaveRoom(ctx), tooManyActions)
				at(15 * time.Second)
			}
			done = callAsync(func() error { return c.LeaveRoom(ctx) })
			expect(t, fresh, leaveRoom, words(leaveRoom+1, errorFlag, 0))
			expect(t, fresh, listRooms, list)
			must(t, <-done)
			for range 5 {
				done = callAsync(func() error { return c.CreateRoom(ctx, "Neu") })
				expect(t, fresh, createRoom, words(createRoom+1, errorFlag, 1))
				if err := <-done; err == nil || err == tooManyActions {
					t.Fatal("expected a server refusal", err)
				}
			}
			trafficRefused(t, c, c.CreateRoom(ctx, "Neu"), tooManyActions)
		})
	}
}
