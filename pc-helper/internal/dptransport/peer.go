// Package dptransport runs a single 32-bit DirectPlay endpoint in a private
// directory. It has no access to the portal or the lobby login.
package dptransport

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

type Config struct {
	GameFolder string
	Server     string
	Nickname   string
	RelayHost  string
	Hosting    bool
	MultiTeam  bool   // Explicit free-play session with two teams per player.
	TeamEdit   bool   // Allow the team-change extension for this attempt.
	Trio       bool   // Separate application, exactly three free-play seats.
	GroupSize  int    // Exactly 4, 5 or 6. Zero for all existing modes, including Trio.
	Password   string `json:"-"`
}

type Event struct {
	Player uint32
	Name   string // Trio and group messages use the DirectPlay short name.
	Data   []byte
	System bool
	Err    error
}

// The first cancellation wins, including an earlier abort by the parent.
var launching = errors.New("handoff to local game")

// Peer is owned by one preparation attempt. Drain Events until closed.
// Its owner must call CloseForLaunch before handing the relay to the game.
type Peer struct {
	ID         uint32
	TeamEdit   bool // Host advertised it, or guest recognized and enabled it.
	Trio       bool // Explicitly confirmed by this helper, never inferred.
	GroupSize  int  // Confirmed fixed capacity. Zero for classic, MultiTeam and Trio.
	Events     <-chan Event
	ctx        context.Context
	cancel     context.CancelCauseFunc
	input      io.WriteCloser
	sendMu     sync.Mutex
	ack        chan uint32
	done       chan struct{}
	cleanupErr error
	handoffErr error
	link       *groupLink
}

// Start waits for both a local DirectPlay player and the relay's confirmation.
// The caller's context remains active for the entire life of the preparation.
func Start(ctx context.Context, cfg Config) (*Peer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var config [52]byte
	defer clear(config[:])
	settings, err := makeSettings(cfg, &config)
	if err != nil {
		return nil, err
	}
	var link *groupLink
	if cfg.GroupSize != 0 {
		link, err = listenGroup(cfg.Server)
		if err != nil {
			return nil, err
		}
		// startStaged either transfers the listener to the child session or
		// returns an error. Never leave a dormant listener behind.
		defer link.listener.Close()
		settings = providerSettings(link.address(), &config)
	}
	dir, err := stage(cfg.GameFolder, settings, config[0])
	if err != nil {
		return nil, err
	}
	return startStaged(ctx, dir, &config, link)
}

func startStaged(ctx context.Context, dir string, config *[52]byte, link *groupLink) (*Peer, error) {
	flags := config[0]
	cmd := exec.Command(filepath.Join(dir, helperName))
	cmd.Dir = dir
	cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot"), "WINDIR=" + os.Getenv("WINDIR"), "TEMP=" + dir, "TMP=" + dir}
	configure(cmd)
	relay := newStatus(flags&hostFlag != 0)
	cmd.Stdout = relay
	output, err := cmd.StderrPipe()
	if err != nil {
		clean(dir)
		return nil, errStage
	}
	input, err := cmd.StdinPipe()
	if err != nil {
		output.Close()
		clean(dir)
		return nil, errStage
	}
	if cmd.Start() != nil {
		output.Close()
		input.Close()
		clean(dir)
		return nil, errConnection
	}
	session, cancel := context.WithCancelCause(ctx)
	events := make(chan Event, 128)
	p := &Peer{ctx: session, cancel: cancel, Events: events, input: input, ack: make(chan uint32, 1), done: make(chan struct{})}
	if link != nil {
		p.link = link
		link.start(cmd.Process.Pid)
	}
	result := make(chan error, 1)
	go p.run(cmd, output, relay.status, result, events, flags)
	_, err = input.Write(config[:])
	clear(config[:])
	if err != nil {
		p.Close()
		return nil, errConnection
	}
	if err = <-result; err != nil {
		p.Close()
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

func (p *Peer) acceptOpened(f frame, flags byte) error {
	if _, err := setupApplication(flags); err != nil || p.ID != 0 || f.id == 0 {
		return errProtocol
	}
	if size := groupSize(flags &^ hostFlag); size != 0 {
		if f.id == ^uint32(0) || len(f.data) != 1 || f.data[0] != flags&^hostFlag {
			return errProtocol
		}
		p.ID, p.GroupSize = f.id, size
		return nil
	}
	edit := len(f.data) == 1 && f.data[0] == teamEditFlag
	trio := len(f.data) == 1 && f.data[0] == trioFlag
	allowed := flags&teamEditFlag != 0
	if len(f.data) != 0 && !edit && !trio ||
		trio != (flags&trioFlag != 0) || trio && f.id == ^uint32(0) ||
		edit && !allowed || flags&hostFlag != 0 && edit != allowed {
		return errProtocol
	}
	p.ID, p.TeamEdit, p.Trio = f.id, edit, trio
	return nil
}

func (p *Peer) event(f frame) (Event, error) {
	named := p.Trio || p.GroupSize != 0
	if p.ID == 0 || (f.kind == namedMessage) != (named && f.id != 0) {
		return Event{}, errProtocol
	}
	if p.GroupSize != 0 && f.id != 0 && (f.id == p.ID || f.name == "") {
		return Event{}, errProtocol
	}
	if named && f.id == 0 {
		if len(f.data) < 4 {
			return Event{}, errProtocol
		}
		switch binary.LittleEndian.Uint32(f.data) {
		case 3, 5: // DPSYS_CREATEPLAYERORGROUP, DPSYS_DESTROYPLAYERORGROUP
			if len(f.data) != 12 {
				return Event{}, errProtocol
			}
		case 0x31, 0x101: // DPSYS_SESSIONLOST, DPSYS_HOST
			if len(f.data) != 4 {
				return Event{}, errProtocol
			}
		default:
			return Event{}, errProtocol
		}
	}
	return Event{Player: f.id, Name: f.name, Data: f.data, System: f.id == 0}, nil
}

func (p *Peer) run(cmd *exec.Cmd, output io.Reader, relay <-chan error, result chan<- error, events chan<- Event, flags byte) {
	defer close(p.done)
	defer close(events)
	frames := make(chan frame, 4)
	go func() {
		defer close(frames)
		for {
			f := readFrame(output)
			frames <- f
			if f.err != nil {
				return
			}
		}
	}()
	startup := time.NewTimer(22 * time.Second)
	defer startup.Stop()
	ready, announced := false, false
	var linkDone <-chan struct{}
	if p.link != nil {
		linkDone = p.link.done
	}
	pump := func() error {
		for {
			if ready && p.ID != 0 && !announced {
				startup.Stop()
				announced = true
				result <- nil
			}
			select {
			case <-linkDone:
				return errRelay
			case <-p.ctx.Done():
				return p.ctx.Err()
			case <-startup.C:
				if !announced {
					return errTimeout
				}
			case err := <-relay:
				if err != nil {
					return err
				}
				ready = true
			case f := <-frames:
				if f.err != nil {
					return f.err
				}
				switch f.kind {
				case groupClosed:
					// Only valid after this side has requested shutdown.
					return errProtocol
				case opened:
					if err := p.acceptOpened(f, flags); err != nil {
						return err
					}
				case sent:
					select {
					case p.ack <- f.id:
					default:
						return errProtocol
					}
				case message, namedMessage:
					event, err := p.event(f)
					if err != nil {
						return err
					}
					select {
					case events <- event:
					default:
						return errors.New("Zu viele gleichzeitige Nachrichten in der Spielvorbereitung.")
					}
				}
			}
		}
	}
	err := pump()
	if !announced {
		result <- err
	} else if p.ctx.Err() == nil {
		select {
		case events <- Event{Err: err}:
		default:
		}
	}
	p.cancel(err)
	// EOF asks only this process to stop. Bound shutdown even if a legacy
	// provider is still blocked in enumeration, Open, Send or Release.
	kill := time.AfterFunc(2*time.Second, func() {
		if p.link != nil {
			p.link.stop()
		}
		_ = cmd.Process.Kill()
	})
	if p.link != nil && !announced {
		p.link.stop()
	}
	_ = p.input.Close()
	recordErr := drainShutdown(frames, p.ID)
	waitErr := cmd.Wait()
	if p.link != nil {
		<-p.link.done
		p.link.stop()
		if p.link.err != nil {
			p.handoffErr = errRelay
		}
	}
	onTime := kill.Stop()
	if p.GroupSize != 0 {
		switch {
		case !announced || err != context.Canceled || context.Cause(p.ctx) != launching:
			p.handoffErr = errHandoffInterrupted
		case !onTime:
			p.handoffErr = errHandoffTimeout
		case recordErr != nil:
			p.handoffErr = recordErr
		case waitErr != nil:
			p.handoffErr = errHandoffExit
		}
		// A relay error set above remains fatal even with a valid record.
	}
	p.cleanupErr = clean(cmd.Dir)
}

// Drain even on failure so the child cannot block on a full pipe. A clean
// local shutdown ends in one final record for our player and an exact EOF.
// Neither this record nor the exit code proves the relay saw a TCP FIN.
func drainShutdown(frames <-chan frame, id uint32) error {
	var status error
	received, ended, invalid := false, false, false
	for f := range frames {
		switch {
		case ended:
			invalid = true
		case f.eof:
			ended = true
		case f.err != nil || received || f.kind == opened:
			invalid = true
		case f.kind == groupClosed:
			received = true
			// No player ID, native status number or remote text is exposed.
			switch {
			case f.id != id || len(f.data) != 8:
				invalid = true
			case int32(binary.LittleEndian.Uint32(f.data)) < 0:
				status = errHandoffPlayer
			case int32(binary.LittleEndian.Uint32(f.data[4:])) < 0:
				status = errHandoffSession
			}
		}
	}
	if invalid || !ended {
		return errHandoffRecord
	}
	if !received {
		return errHandoffMissing
	}
	return status
}

// Send waits for the result of IDirectPlay3::Send. Use zero for broadcast.
func (p *Peer) Send(player uint32, data []byte) error {
	if len(data) == 0 || len(data) > maxMessage {
		return errors.New("Ungültige Länge einer DirectPlay-Nachricht.")
	}
	p.sendMu.Lock()
	defer p.sendMu.Unlock()
	if p.ctx.Err() != nil {
		return errClosed
	}
	timer := time.AfterFunc(12*time.Second, func() { p.cancel(errTimeout) })
	defer timer.Stop()
	buffer := make([]byte, len(data)+8)
	binary.LittleEndian.PutUint32(buffer, player)
	binary.LittleEndian.PutUint32(buffer[4:], uint32(len(data)))
	copy(buffer[8:], data)
	if _, err := p.input.Write(buffer); err != nil {
		p.cancel(errConnection)
		return errConnection
	}
	select {
	case id := <-p.ack:
		if id != player {
			p.cancel(errProtocol)
			return errProtocol
		}
		return nil
	case <-p.ctx.Done():
		return errClosed
	}
}

// Close is idempotent. It waits for process exit and profile cleanup.
func (p *Peer) Close() error {
	p.cancel(nil)
	<-p.done
	return p.cleanupErr
}

// CloseForLaunch additionally requires a successful native shutdown for
// four to six players. Ordinary cancellation only needs Close.
func (p *Peer) CloseForLaunch() error {
	p.cancel(launching)
	<-p.done
	if p.cleanupErr != nil {
		return p.cleanupErr
	}
	return p.handoffErr
}
