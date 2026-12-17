package lobby

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// Every successful test dial returns an in-memory pipe.
func scripted(t *testing.T) (*Client, net.Conn, *atomic.Int32) {
	t.Helper()
	local, peer := net.Pipe()
	must(t, peer.SetDeadline(time.Now().Add(10*time.Second)))
	var attempts atomic.Int32
	c := New(Options{DialContext: func(context.Context, string, string) (net.Conn, error) {
		if attempts.Add(1) != 1 {
			return nil, errors.New("unexpected extra dial")
		}
		return local, nil
	}})
	c.times.retryDelay = 10 * time.Millisecond
	t.Cleanup(func() { c.Close(); peer.Close() })
	return c, peer, &attempts
}

func reconnectPipe(t *testing.T, success int32) (*Client, net.Conn, net.Conn, *atomic.Int32) {
	t.Helper()
	a, first := net.Pipe()
	b, second := net.Pipe()
	var attempts atomic.Int32
	c := New(Options{DialContext: func(context.Context, string, string) (net.Conn, error) {
		switch attempts.Add(1) {
		case 1:
			return a, nil
		case success:
			return b, nil
		default:
			return nil, errors.New("offline")
		}
	}})
	c.times.retryDelay = 5 * time.Millisecond
	c.times.tick = time.Hour
	for _, conn := range []net.Conn{a, b, first, second} {
		must(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
		t.Cleanup(func() { conn.Close() })
	}
	t.Cleanup(c.Close)
	return c, first, second, &attempts
}

func callAsync(fn func() error) <-chan error {
	result := make(chan error, 1)
	go func() { result <- fn() }()
	return result
}

func expect(t *testing.T, peer net.Conn, code int, reply []byte) {
	t.Helper()
	p, err := readPacket(peer)
	must(t, err)
	if p.code != code {
		t.Fatalf("packet %d instead of %d", p.code, code)
	}
	if reply != nil {
		_, err = peer.Write(reply)
		must(t, err)
	}
}

func row(id int, name string, protected bool) []byte {
	b := named(createRoom, name, "", 0, protected, 0)
	return append(words(listItem, v1|nameFlag|sessionFlag, id), b[20:]...)
}

func rows(entries ...[]byte) []byte {
	var b []byte
	for _, entry := range entries {
		b = append(b, entry...)
	}
	return append(b, words(listEnd, 0)...)
}

func openScripted(t *testing.T, c *Client, peer net.Conn) {
	t.Helper()
	ready := callAsync(func() error { return c.Connect(context.Background(), FragNet, "Jano", "Raum") })
	expect(t, peer, login, words(601, v1|errorFlag, 5, 0))
	expect(t, peer, listRooms, rows(row(20, "Raum", false), row(22, "Privat", true)))
	expect(t, peer, joinRoom, words(801, errorFlag, 0))
	expect(t, peer, listUsers, rows(row(5, "Jano", false)))
	expect(t, peer, listGames, rows(row(28, "Spiel", false)))
	must(t, <-ready)
}

func waitState(t *testing.T, c *Client, ok func(Snapshot) bool) Snapshot {
	t.Helper()
	limit := time.Now().Add(5 * time.Second)
	for time.Now().Before(limit) {
		view := c.Snapshot()
		if ok(view) {
			return view
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("lobby did not reach expected state")
	return Snapshot{}
}

func privateList(t *testing.T, peer net.Conn, other ...[]byte) {
	t.Helper()
	expect(t, peer, listRooms, rows(row(20, "Raum", false)))
	expect(t, peer, listUsers, rows(append([][]byte{row(5, "Jano", false)}, other...)...))
	expect(t, peer, listGames, rows())
}
