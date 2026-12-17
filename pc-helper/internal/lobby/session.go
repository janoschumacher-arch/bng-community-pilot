package lobby

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"time"
)

// One reader per live socket. The actor in run owns every mutable lobby field
// and is the only sender. A new socket never sees an old socket's packet queue.
type received struct {
	p   packet
	err error
}

type wire struct {
	conn    net.Conn
	packets chan received
	stop    chan struct{}
	done    chan struct{}
}

func startReader(conn net.Conn, timeout time.Duration) *wire {
	w := &wire{conn: conn, packets: make(chan received, 32), stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		r := bufio.NewReader(conn)
		for {
			// Idle silence is normal. Once the first byte arrives, the whole
			// packet must complete within one timeout, even if fragmented.
			var p packet
			_, err := r.Peek(1)
			if err == nil {
				err = conn.SetReadDeadline(time.Now().Add(timeout))
			}
			if err == nil {
				p, err = readPacket(r)
			}
			if err == nil {
				err = conn.SetReadDeadline(time.Time{})
			}
			select {
			case w.packets <- received{p, err}:
			case <-w.stop:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return w
}

func (w *wire) close() {
	close(w.stop)
	_ = w.conn.Close()
	<-w.done
}

type session struct {
	client      *Client
	life        context.Context
	cancel      context.CancelFunc
	commands    chan command
	done        chan struct{}
	wire        *wire
	state       Snapshot
	restore     string
	userID      int
	privateSeq  uint64
	refreshed   time.Time
	checkedAt   time.Time
	dirty       bool
	roomDirty   bool
	retries     int
	recovering  bool
	retry       *time.Timer
	lastAuto    time.Time
	stableSince time.Time
	lastList    time.Time
}

// A refusal is a completed, unambiguous server exchange or a local input
// error. Other failures invalidate the stream, including a timed-out reply.
type refusal string

func (e refusal) Error() string { return string(e) }

const nameTaken refusal = "Dieser Spielername ist bereits belegt."

var errConnection = errors.New("Die Verbindung zur Lobby wurde unterbrochen.")

type phaseTimeout string

func (p phaseTimeout) Error() string { return string(p) }
func (p phaseTimeout) Unwrap() error { return context.DeadlineExceeded }

func timeoutAt(err error, message phaseTimeout) error {
	var networkError net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &networkError) && networkError.Timeout()) {
		return message
	}
	return err
}

func publicError(err error) error {
	if err == nil {
		return nil
	}
	var refused refusal
	var timeout phaseTimeout
	switch {
	case errors.As(err, &timeout):
		return timeout
	case errors.As(err, &refused), errors.Is(err, ErrStale), errors.Is(err, errProtocol):
		return err
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("Die Lobby antwortet nicht rechtzeitig.")
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return errors.New("Die Lobby antwortet nicht rechtzeitig.")
	}
	return errConnection
}

func (s *session) drop() {
	s.lastAuto, s.stableSince, s.lastList = time.Time{}, time.Time{}, time.Time{}
	if s.wire != nil {
		s.wire.close()
		s.wire = nil
	}
	s.dirty = false
	s.roomDirty = false
	s.userID = 0
	s.state = Snapshot{Server: s.state.Server, Nickname: s.state.Nickname, Nation: s.state.Nation, Connection: s.state.Connection}
}

func (s *session) publish() {
	if s.life.Err() == nil {
		s.client.publish(s.state)
	}
}

func (s *session) run(initial context.Context, ready chan<- error) {
	defer close(s.done)
	defer func() {
		if s.retry != nil {
			s.retry.Stop()
		}
		s.drop()
	}()
	err := s.connect(initial, false)
	if err != nil {
		if s.life.Err() == nil && !errors.Is(initial.Err(), context.Canceled) && !errors.Is(err, errCooling) {
			s.noteFailure(err)
		}
		s.drop()
		s.state.Error = publicError(err).Error()
		if initial.Err() != nil {
			s.state.Error = "Anmeldung abgebrochen."
		}
		s.publish()
		switch {
		case initial.Err() != nil:
			ready <- initial.Err()
		case s.life.Err() != nil:
			ready <- ErrDisconnected
		default:
			ready <- publicError(err)
		}
		return
	}
	ready <- nil
	clock := time.NewTicker(s.client.times.tick)
	defer clock.Stop()
	for {
		var incoming <-chan received
		var retry <-chan time.Time
		if s.wire != nil {
			incoming = s.wire.packets
		}
		if s.retry != nil {
			retry = s.retry.C
		}
		if incoming == nil && retry == nil {
			return
		}
		select {
		case <-s.life.Done():
			return
		case <-retry:
			s.retry = nil
			if err := s.connect(s.life, true); err != nil {
				s.lost(err)
			}
		case msg := <-incoming:
			if msg.err != nil {
				s.lost(msg.err)
				continue
			}
			if s.notify(msg.p) {
				s.publish()
			}
		case <-clock.C:
			if s.wire != nil && s.autoRefreshDue() {
				s.lastAuto = s.client.times.now()
				if err := s.refresh(s.life); err != nil {
					s.lost(err)
				} else {
					s.publish()
				}
			}
		case cmd := <-s.commands:
			cmd.done <- s.execute(cmd)
		}
	}
}

func (s *session) execute(cmd command) error {
	if err := cmd.ctx.Err(); err != nil {
		return err
	}
	if !s.state.Connected || s.life.Err() != nil || cmd.current.Connection != s.state.Connection ||
		cmd.current.RoomID != s.state.RoomID || cmd.current.RoomName != s.state.RoomName {
		return ErrStale
	}
	if (cmd.current.Published == nil) != (s.state.Published == nil) {
		return ErrStale
	}
	s.state.Error = ""
	// A newly submitted action can beat the first ticker event after resume.
	// Probe first so we never replay it on a re-established connection.
	var err error
	if s.overdue() {
		err = s.refresh(cmd.ctx)
	}
	if err == nil {
		err = cmd.action(cmd.ctx, s)
	}
	if s.life.Err() != nil {
		return ErrDisconnected
	}
	var rejected refusal
	switch {
	case err == nil:
		s.publish()
	case s.state.Connected && (errors.As(err, &rejected) || errors.Is(err, ErrStale)):
		s.state.Error = err.Error()
		s.publish()
	default:
		// Never retry an operation. In particular the peer might already
		// have received a chat line or a game announcement.
		s.lost(err)
	}
	if cmd.ctx.Err() != nil {
		return cmd.ctx.Err()
	}
	return publicError(err)
}

func (s *session) lost(err error) {
	if s.state.Connected && s.overdue() {
		s.recovering = true
	}
	s.drop()
	if s.life.Err() != nil {
		return
	}
	s.state.Error = publicError(err).Error()
	var rejected refusal
	limit := 2
	if s.recovering {
		// After a long silence the network adapter may still be waking up.
		limit = 5
	}
	if errors.Is(err, errCooling) {
		s.publish()
		return
	}
	delay := s.noteFailure(err)
	if s.retries < limit && !s.guard().atLimit(s.client.times.now()) && !errors.Is(err, errProtocol) && (!errors.As(err, &rejected) || rejected == nameTaken) {
		s.retries++
		s.state.Reconnecting = true
		s.retry = time.NewTimer(delay)
	}
	s.publish()
}

func (s *session) connect(ctx context.Context, reconnecting bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.guard().admit(s.client.times.now()) {
		return errCooling
	}
	s.state.Connection++
	s.state.Connecting = true
	s.state.Reconnecting = reconnecting
	s.publish()
	dialCtx, cancel := context.WithTimeout(ctx, s.client.times.timeout)
	stop := context.AfterFunc(s.life, cancel)
	conn, err := s.client.opts.DialContext(dialCtx, "tcp", address(s.state.Server))
	stop()
	cancel()
	if err != nil {
		return timeoutAt(err, "Die TCP-Verbindung zum Lobbyserver kam nicht rechtzeitig zustande.")
	}
	if conn == nil {
		return errConnection
	}
	s.wire = startReader(conn, s.client.times.timeout)
	p, err := s.reply(ctx, login, named(login, s.state.Nickname, "", 0, false, s.state.Nation))
	if err != nil {
		return timeoutAt(err, "Die Lobby hat die Anmeldung nicht rechtzeitig beantwortet.")
	}
	if p.failure == 1 {
		return nameTaken
	}
	if p.failure != 0 || p.value1 <= 0 {
		return refusal("Der Server hat die Anmeldung abgelehnt.")
	}
	s.userID = p.value1
	if err := s.rooms(ctx); err != nil {
		return timeoutAt(err, "Nach der Anmeldung ist die Raumliste nicht rechtzeitig eingetroffen.")
	}
	var note string
	if s.restore != "" {
		// A login notification can overlap the first room list. Give the
		// chosen room one clean lookup before falling back to room selection.
		if err := s.confirmRooms(ctx); err != nil && !errors.Is(err, ErrStale) {
			return timeoutAt(err, "Nach der Anmeldung ist die Raumliste nicht rechtzeitig eingetroffen.")
		}
		// A previous numeric ID can be recycled after disconnect. Restore
		// only one unambiguous, accessible room with the original name.
		found, problem := roomByName(s.state.Rooms, s.restore)
		switch {
		case s.roomDirty:
			note = "Die Raumliste hat sich erneut geändert. Aktualisiere sie und wähle einen Raum."
		case problem != "":
			note = problem.Error()
		case found.ID == 0:
			note = "Der gewünschte Raum fehlt in der Liste. Aktualisiere sie oder wähle einen anderen Raum."
		default:
			if err := s.join(ctx, found.ID, found.Name); err != nil {
				var rejected refusal
				if !errors.As(err, &rejected) {
					return err
				}
				note = rejected.Error() + " Aktualisiere die Raumliste."
			}
		}
		if s.state.RoomID == 0 {
			s.restore = ""
		}
	}
	if err := s.contents(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.life.Err(); err != nil {
		return err
	}
	s.state.Connected = true
	s.state.Connecting = false
	s.state.Reconnecting = false
	s.state.Error = note
	s.publish()
	return nil
}

// exchange bounds the complete reply, not only individual reads. All tables
// end with the same marker, so at most one request may be in flight.
func (s *session) exchange(ctx context.Context, request []byte, accept func(packet) bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.life.Err(); err != nil {
		return err
	}
	conn := s.wire.conn
	deadline := time.Now().Add(s.client.times.timeout)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	if err := conn.SetWriteDeadline(deadline); err != nil {
		return err
	}
	// Closing the socket interrupts a blocked write on cancellation.
	closeConn := func() { _ = conn.Close() }
	stopCtx := context.AfterFunc(ctx, closeConn)
	stopLife := context.AfterFunc(s.life, closeConn)
	defer stopCtx()
	defer stopLife()
	n, err := conn.Write(request)
	if err != nil {
		return err
	}
	if n != len(request) {
		return io.ErrShortWrite
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	for i := 0; i < maxPackets; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.life.Done():
			return s.life.Err()
		case <-timer.C:
			return context.DeadlineExceeded
		case msg := <-s.wire.packets:
			if msg.err != nil {
				return msg.err
			}
			if accept(msg.p) {
				if err := ctx.Err(); err != nil {
					return err
				}
				return s.life.Err()
			}
			s.notify(msg.p)
		}
	}
	return errProtocol
}

func (s *session) reply(ctx context.Context, code int, b []byte) (packet, error) {
	var reply packet
	err := s.exchange(ctx, b, func(p packet) bool {
		if p.code == code+1 {
			reply = p
			return true
		}
		return false
	})
	return reply, err
}
