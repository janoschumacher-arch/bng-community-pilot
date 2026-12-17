package dptransport

import (
	"context"
	"crypto/rand"
	"io"
	"net"
	"sync/atomic"
	"time"
)

// A fixed group has one private helper per Windows process. The provider
// closes its TCP connection synchronously in DirectPlay.Close, while other
// participants may still be answering. Own the upstream half-close here,
// outside the lifetime of the provider. The game itself connects directly.
type groupLink struct {
	listener *net.TCPListener
	upstream string
	stop     context.CancelFunc
	done     chan struct{}
	err      error // read only after done
}

func listenGroup(server string) (*groupLink, error) {
	address := serverAddress(server)
	if address == "" {
		return nil, errRelay
	}
	// Worm2NAT fixes the port at 9000. Bind exactly one random IPv4
	// loopback address. Never bind wildcard, LAN or the fixture address.
	for i := 0; i < 4; i++ {
		var b [3]byte
		if _, err := rand.Read(b[:]); err != nil {
			return nil, errStage
		}
		ip := net.IPv4(127, 1+b[0]%254, b[1], 1+b[2]%254)
		l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: ip, Port: 9000})
		if err == nil {
			return &groupLink{listener: l, upstream: net.JoinHostPort(address, "9000"), done: make(chan struct{})}, nil
		}
	}
	return nil, errStage
}

func (l *groupLink) address() string {
	return l.listener.Addr().(*net.TCPAddr).IP.String()
}

func (l *groupLink) start(pid int) {
	// The preparation context ends before the final DirectPlay messages.
	// Peer.run cancels this separate lifetime on abort or shutdown timeout.
	ctx, stop := context.WithCancel(context.Background())
	l.stop = stop
	go func() {
		defer close(l.done)
		l.err = l.serve(ctx, pid)
	}()
}

func (l *groupLink) serve(ctx context.Context, pid int) error {
	cancelAccept := context.AfterFunc(ctx, func() { l.listener.Close() })
	client, err := l.listener.AcceptTCP()
	cancelAccept()
	l.listener.Close()
	if err != nil {
		return errRelay
	}
	defer client.Close()
	// Authenticate the local peer before opening even one connection to
	// the selected server. Neither endpoint is supplied by that peer.
	if !ownsLocalClient(client, pid) {
		return errRelay
	}
	dial := net.Dialer{Timeout: 10 * time.Second}
	remote, err := dial.DialContext(ctx, "tcp4", l.upstream)
	if err != nil {
		return errRelay
	}
	defer remote.Close()
	return forwardGroup(ctx, client, remote.(*net.TCPConn))
}

// Forward both streams, including all replies, until EOF. No protocol
// parsing, rewriting, recording, reconnect or exception for a reset.
func forwardGroup(ctx context.Context, client, remote *net.TCPConn) error {
	closeBoth := func() {
		client.Close()
		remote.Close()
	}
	cancel := context.AfterFunc(ctx, closeBoth)
	defer cancel()
	var finishing atomic.Bool
	back := make(chan error, 1)
	go func() {
		_, err := io.Copy(client, remote)
		if err != nil || !finishing.Load() {
			closeBoth()
			err = errRelay
		}
		back <- err
	}()
	_, err := io.Copy(remote, client)
	if err == nil {
		finishing.Store(true)
		err = remote.CloseWrite()
	}
	if err != nil {
		closeBoth()
	}
	if reply := <-back; reply != nil || err != nil || ctx.Err() != nil {
		return errRelay
	}
	return nil
}
