// Package watch accompanies one Worms 2 round in a game folder: it records
// stats.dat before the round, reads GAME.DAT when the game writes it for the
// round and reads a stable result while the game runs or after it ended.
package watch

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"bngpilot/pc-helper/internal/w2file"
)

// Kinds of progress events during an observation.
const (
	EventArmed     = "armed"     // state before the round is recorded
	EventRunning   = "running"   // one game process is being observed
	EventGame      = "game"      // the round's GAME.DAT was read
	EventCompleted = "completed" // a stable result was read while the game runs
	EventEnded     = "ended"     // the game process ended
	EventSettled   = "settled"   // stats.dat was read
	EventFailed    = "failed"    // the round cannot be reported; the reason follows
)

// Event is one line of progress for the player.
type Event struct {
	Kind string
	Text string
	At   time.Time
}

// Options tunes the observation. Tests shorten everything.
type Options struct {
	Launched    <-chan Launch // Only set for a private, menu-launched network game.
	IdlePoll    time.Duration // process queries while no game runs
	Poll        time.Duration // process queries while the game runs and after it ended
	SettlePoll  time.Duration // stats.dat reads after the game ended
	StableWait  time.Duration // time between two identical reads that makes a file stable
	SettleLimit time.Duration
	ErrorLimit  int // consecutive failed process queries that end the observation
	Sleep       func(context.Context, time.Duration) error
	Now         func() time.Time
	ReadFile    func(string) (w2file.FileState, []byte, error) // test injection; defaults to w2file.ReadFile
	Report      func(Event)
}

// DefaultOptions waits patiently: a round may start an hour after arming.
func DefaultOptions() Options {
	return Options{
		IdlePoll:    5 * time.Second,
		Poll:        2 * time.Second,
		SettlePoll:  500 * time.Millisecond,
		StableWait:  time.Second,
		SettleLimit: 20 * time.Second,
		ErrorLimit:  3,
		Sleep: func(ctx context.Context, d time.Duration) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
				return nil
			}
		},
		Now:      time.Now,
		ReadFile: w2file.ReadFile,
	}
}

func (o Options) withDefaults() Options {
	d := DefaultOptions()
	if o.IdlePoll <= 0 {
		o.IdlePoll = d.IdlePoll
	}
	if o.Poll <= 0 {
		o.Poll = d.Poll
	}
	if o.SettlePoll <= 0 {
		o.SettlePoll = d.SettlePoll
	}
	if o.StableWait <= 0 {
		o.StableWait = d.StableWait
	}
	if o.SettleLimit <= 0 {
		o.SettleLimit = d.SettleLimit
	}
	if o.StableWait < o.SettlePoll {
		// Two reads need a pause in between to be a stability signal.
		o.StableWait = o.SettlePoll
	}
	if o.SettleLimit < o.StableWait {
		o.SettleLimit = o.StableWait * 2
	}
	if o.ErrorLimit < 1 {
		o.ErrorLimit = d.ErrorLimit
	}
	if o.Sleep == nil {
		o.Sleep = d.Sleep
	}
	if o.Now == nil {
		o.Now = d.Now
	}
	if o.ReadFile == nil {
		o.ReadFile = w2file.ReadFile
	}
	return o
}

// ValidateFolder checks that the folder is a Worms 2 installation with its
// DATA folder. stats.dat may be missing before the first round.
func ValidateFolder(folder string) error {
	if folder == "" {
		return errors.New("Kein Spielordner angegeben.")
	}
	data := filepath.Join(folder, "DATA")
	info, err := os.Stat(data)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("In „%s“ gibt es keinen Ordner DATA. Wähle den Installationsordner von Worms 2.", folder)
	}
	game, err := os.Stat(filepath.Join(data, w2file.GameFile))
	if err != nil || !game.Mode().IsRegular() {
		return fmt.Errorf("In „%s“ fehlt %s. Wähle den Ordner, in dem das Spiel seine Daten hat.",
			filepath.Join(folder, "DATA"), w2file.GameFile)
	}
	return nil
}

// Round is the observed round and, for a live capture, the process that must
// disappear before another match may be armed.
type Round struct {
	Capture w2file.Capture
	Process Process
	Running bool // the result was captured while Process was still running
}

// Run observes the folder until a new stable result is read while the game is
// running, the game process ended and its result was read, or the round turned
// out to be unclear. The returned capture feeds w2file.Decide. An error means
// the observation itself failed; nothing is reported then.
func Run(ctx context.Context, folder string, lister ProcessLister, opt Options) (Round, error) {
	o := &observation{
		ctx:       ctx,
		folder:    folder,
		lister:    lister,
		opt:       opt.withDefaults(),
		statsPath: filepath.Join(folder, "DATA", w2file.StatsFile),
		gamePath:  filepath.Join(folder, "DATA", w2file.GameFile),
	}
	if lister == nil {
		return Round{}, errors.New("Ohne Prozessbeobachtung kann keine Runde begleitet werden.")
	}
	return o.run()
}

type sample struct {
	state   w2file.FileState
	content []byte
	since   time.Time
}

type observation struct {
	launch         *Launch
	ctx            context.Context
	folder         string
	lister         ProcessLister
	opt            Options
	statsPath      string
	gamePath       string
	capture        w2file.Capture
	failures       int
	armed          bool
	running        *Process
	game           w2file.FileState // pinned state, including a candidate seen before a lock
	gameBytes      []byte           // set only after full stability and launch checks
	gameRetryUsed  bool
	candidate      *sample
	statsCandidate *sample
	live           bool
}

func (o *observation) run() (Round, error) {
	before, _, err := o.opt.ReadFile(o.statsPath)
	if err != nil {
		return o.result(), err
	}
	gameBefore, _, err := o.opt.ReadFile(o.gamePath)
	if err != nil {
		return o.result(), err
	}
	o.capture.Before = before
	for {
		if err := o.ctx.Err(); err != nil {
			return o.result(), err
		}
		procs, ok, err := o.query()
		if err != nil {
			return o.result(), err
		}
		if ok {
			if o.opt.Launched != nil && o.launch == nil {
				if len(procs) > 0 {
					o.fail(w2file.ReasonAmbiguousProcess, "Vor der Freigabe lief bereits ein Spiel.")
					return o.result(), nil
				}
				if err := o.awaitLaunch(); err != nil || o.launch == nil {
					return o.result(), err
				}
				continue
			}
			if done, err := o.step(procs, gameBefore); done {
				return o.result(), err
			}
		}
		if o.running == nil {
			o.pause(o.opt.IdlePoll)
		} else {
			o.pause(o.opt.Poll)
		}
	}
}

func (o *observation) result() Round {
	round := Round{Capture: o.capture, Running: o.live}
	if o.running != nil {
		round.Process = *o.running
	}
	return round
}

// query asks for the game processes. ok is false when a single query failed
// and the observation tolerates it; err ends the observation.
func (o *observation) query() (procs []Process, ok bool, err error) {
	procs, err = o.lister.Running(o.ctx)
	if err == nil {
		o.failures = 0
		return procs, true, nil
	}
	if errors.Is(err, ErrUnsupported) {
		return nil, false, fmt.Errorf("Die Spielprozesse lassen sich hier nicht abfragen: %w", err)
	}
	o.failures++
	o.emit(EventFailed, fmt.Sprintf("Die Prozessabfrage schlug fehl (%d von %d): %v", o.failures, o.opt.ErrorLimit, err))
	if o.failures >= o.opt.ErrorLimit {
		return nil, false, fmt.Errorf("Die Spielprozesse konnten mehrfach nicht abgefragt werden: %w", err)
	}
	return nil, false, nil
}

func (o *observation) step(procs []Process, gameBefore w2file.FileState) (bool, error) {
	if o.launch != nil && len(procs) == 1 && !o.launch.matches(procs[0], o.folder) {
		return o.fail(w2file.ReasonAmbiguousProcess, "Prozess, Startzeit oder Pfad passen nicht zur gestarteten Runde.")
	}
	switch {
	case o.running == nil && len(procs) == 0:
		if o.launch != nil {
			select {
			case <-o.launch.Exit:
				return o.fail(w2file.ReasonAmbiguousProcess, "Das Spiel endete vor der ersten bestätigten Prozessabfrage.")
			default:
			}
		}
		o.arm()
		return false, nil
	case o.running == nil && len(procs) == 1:
		o.capture.Processes = 1
		if !identifiable(procs[0]) {
			return o.fail(w2file.ReasonAmbiguousProcess,
				"Windows liefert für worms2.exe keine Startzeit. Dadurch lässt sich ein neuer Prozess mit wiederverwendeter PID nicht sicher ausschließen; melde das Ergebnis im Browser.")
		}
		if !sameFolder(procs[0].Path, o.folder) {
			return o.fail(w2file.ReasonAmbiguousProcess, fmt.Sprintf(
				"Das laufende Worms 2 gehört nicht zum gewählten Spielordner, sondern wurde aus „%s“ gestartet. "+
					"Wähle diesen Ordner oder melde das Ergebnis im Browser.", filepath.Dir(procs[0].Path)))
		}
		o.arm()
		o.running = &procs[0]
		o.capture.Processes = 1
		o.emit(EventRunning, fmt.Sprintf("Worms 2 läuft (Prozess %d%s). Begleite die Runde; das Ergebnis wird bei laufendem Spiel oder nach dem Prozessende gelesen.",
			procs[0].PID, startedSuffix(procs[0], o.now())))
	case o.running == nil && len(procs) > 1:
		o.capture.Processes = len(procs)
		return o.fail(w2file.ReasonAmbiguousProcess, fmt.Sprintf(
			"%d Worms-2-Prozesse laufen gleichzeitig. Schließe alle bis auf einen und starte die Beobachtung neu; "+
				"oder melde das Ergebnis im Browser.", len(procs)))
	case o.running != nil && len(procs) == 0:
		if done, err := o.confirmExit(true); done {
			return done, err
		}
		o.emit(EventEnded, "Worms 2 wurde beendet. Prüfe stats.dat …")
		return o.settle()
	case o.running != nil && len(procs) == 1 && sameProcess(*o.running, procs[0]):
	default:
		o.capture.Processes = len(procs)
		if o.capture.Processes == 1 {
			o.capture.Processes = 2
		}
		return o.fail(w2file.ReasonAmbiguousProcess,
			"Während der Runde kam ein weiterer oder ein neuer worms2.exe-Prozess dazu. Welcher die Dateien geschrieben hat, lässt sich nicht sagen; melde das Ergebnis im Browser.")
	}
	done, err := o.trackGame(gameBefore)
	if err != nil && o.launch != nil && !o.gameRetryUsed &&
		w2file.IsTransientReadError(err) && !errors.Is(err, w2file.ErrChangingRead) {
		// Allow one sharing/lock violation during an identified launch. The
		// next poll checks the process again before either file can count.
		// Pin even a tentative GAME.DAT, but restart both stability windows.
		o.gameRetryUsed = true
		if o.candidate != nil {
			o.game = o.candidate.state
		}
		o.candidate, o.statsCandidate = nil, nil
		return false, nil
	}
	if done || err != nil || o.gameBytes == nil {
		return done, err
	}
	return o.trackStats()
}

func (o *observation) arm() {
	if o.armed {
		return
	}
	o.armed = true
	state := "stats.dat fehlt"
	if o.capture.Before.Exists {
		state = fmt.Sprintf("stats.dat vorhanden, %d Bytes, geändert %s", o.capture.Before.Size,
			o.capture.Before.Modified.Format("15:04:05"))
	}
	o.emit(EventArmed, "Zustand vor der Runde erfasst ("+state+"). Warte auf Worms 2 …")
}

// trackGame reads GAME.DAT while the game runs. The round's file is the first
// stable version the game wrote after the observation started.
func (o *observation) trackGame(gameBefore w2file.FileState) (bool, error) {
	state, content, err := o.opt.ReadFile(o.gamePath)
	if err != nil {
		return true, err
	}
	usable := state.Exists && state.Size == w2file.GameBytes && w2file.IsGameFile(content)
	switch {
	case !usable:
		if o.game.Exists {
			return o.fail(w2file.ReasonGameChanged,
				"GAME.DAT wurde nach Rundenbeginn entfernt oder beschädigt. Die Runde lässt sich nicht zuordnen; melde das Ergebnis im Browser.")
		}
		o.candidate = nil
	case o.game.Exists && !state.Same(o.game):
		return o.fail(w2file.ReasonGameChanged,
			"GAME.DAT wurde nach Rundenbeginn erneut geschrieben. Es kann eine andere Runde beschreiben; melde das Ergebnis im Browser.")
	case o.gameBytes == nil && !state.Same(gameBefore):
		if o.candidate != nil && state.Same(o.candidate.state) {
			if o.now().Sub(o.candidate.since) >= o.opt.StableWait {
				if o.launch != nil && sha256.Sum256(o.candidate.content) != o.launch.GameHash {
					return o.fail(w2file.ReasonGameChanged, "GAME.DAT passt nicht zur ausgehandelten Runde.")
				}
				o.game, o.gameBytes = state, o.candidate.content
				o.emit(EventGame, fmt.Sprintf("GAME.DAT der Runde gelesen (neu geschrieben %s).", state.Modified.Format("15:04:05")))
			}
		} else {
			o.candidate = &sample{state: state, content: content, since: o.now()}
		}
	}
	return false, nil
}

// trackStats accepts only a new, complete and completed stats.dat. Two
// identical file states must be at least StableWait apart; partial, changing
// and unfinished files leave the observation pending.
func (o *observation) trackStats() (bool, error) {
	state, content, err := o.opt.ReadFile(o.statsPath)
	if err != nil {
		if w2file.IsTransientReadError(err) {
			o.statsCandidate = nil
			return false, nil
		}
		return true, err
	}
	usable := state.Exists && !state.Same(o.capture.Before) && w2file.IsCompletedStats(content)
	if !usable {
		o.statsCandidate = nil
		return false, nil
	}
	now := o.now()
	if o.statsCandidate == nil || !state.Same(o.statsCandidate.state) {
		o.statsCandidate = &sample{state: state, content: content, since: now}
		return false, nil
	}
	if now.Sub(o.statsCandidate.since) < o.opt.StableWait {
		return false, nil
	}
	if done, err := o.confirmExit(false); done {
		return done, err
	}
	o.capture.After, o.capture.Stats = state, content
	o.capture.Game = o.gameBytes
	o.live = true
	o.emit(EventCompleted, fmt.Sprintf("stats.dat ist fertig geschrieben (%d Bytes); Worms 2 läuft weiter.", state.Size))
	return true, nil
}

// settle waits until stats.dat stops changing after the game ended.
func (o *observation) settle() (bool, error) {
	var last w2file.FileState
	var lastContent []byte
	var since time.Time
	nextQuery := time.Time{}
	deadline := o.now().Add(o.opt.SettleLimit)
	for {
		if err := o.ctx.Err(); err != nil {
			return true, err
		}
		now := o.now()
		if now.After(nextQuery) {
			procs, ok, err := o.query()
			if err != nil {
				return true, err
			}
			if ok && len(procs) > 0 {
				o.capture.Processes = 2
				return o.fail(w2file.ReasonAmbiguousProcess,
					"Worms 2 wurde erneut gestartet, bevor das Ergebnis gelesen war. Die Dateien können zur neuen Runde gehören; melde das Ergebnis im Browser.")
			}
			nextQuery = now.Add(o.opt.Poll)
		}
		state, content, err := o.opt.ReadFile(o.statsPath)
		if err != nil {
			if !w2file.IsTransientReadError(err) {
				return true, err
			}
			// An active write is not a stable missing or old file. Discard any
			// candidate and keep the post-exit fallback bounded by SettleLimit.
			last, lastContent, since = w2file.FileState{}, nil, time.Time{}
			if !now.Before(deadline) {
				o.capture.After, o.capture.Stats = last, lastContent
				return o.fail(w2file.ReasonUnstable, fmt.Sprintf(
					"stats.dat wurde %s nach Spielende noch geschrieben oder verändert. Melde das Ergebnis im Browser.", o.opt.SettleLimit))
			}
			o.pause(o.opt.SettlePoll)
			continue
		}
		if !since.IsZero() && state.Same(last) && now.Sub(since) >= o.opt.StableWait {
			o.capture.After, o.capture.Stats = state, content
			text := "stats.dat wurde nicht neu geschrieben"
			if state.Exists && !state.Same(o.capture.Before) {
				text = fmt.Sprintf("stats.dat neu geschrieben (%d Bytes, geändert %s)", state.Size, state.Modified.Format("15:04:05"))
			} else if state.Exists {
				text = fmt.Sprintf("stats.dat unverändert (geändert %s)", state.Modified.Format("15:04:05"))
			}
			o.emit(EventSettled, text+".")
			o.capture.Game = o.gameBytes
			return true, o.checkGame()
		}
		if since.IsZero() || !state.Same(last) {
			last, lastContent, since = state, content, now
		}
		if !now.Before(deadline) {
			o.capture.After, o.capture.Stats = last, lastContent
			return o.fail(w2file.ReasonUnstable, fmt.Sprintf(
				"stats.dat wurde %s nach Spielende noch geschrieben oder verändert. Melde das Ergebnis im Browser.", o.opt.SettleLimit))
		}
		o.pause(o.opt.SettlePoll)
	}
}

// checkGame makes sure nothing rewrote GAME.DAT between the round and now.
func (o *observation) checkGame() error {
	state, _, err := o.opt.ReadFile(o.gamePath)
	if err != nil {
		return err
	}
	if o.gameBytes == nil {
		o.fail(w2file.ReasonGameStale,
			"GAME.DAT wurde während des Spiels nicht neu geschrieben. Es fehlt die Zuordnung zu dieser Runde; melde das Ergebnis im Browser.")
		return nil
	}
	if !state.Same(o.game) {
		o.fail(w2file.ReasonGameChanged,
			"GAME.DAT wurde nach der Runde verändert. Es fehlt die Zuordnung zu dieser Runde; melde das Ergebnis im Browser.")
	}
	return nil
}

func (o *observation) fail(reason, detail string) (bool, error) {
	o.capture.Issue = &w2file.Issue{Reason: reason, Detail: detail}
	o.emit(EventFailed, detail)
	return true, nil
}

func (o *observation) now() time.Time { return o.opt.Now() }

func (o *observation) emit(kind, text string) {
	if o.opt.Report != nil {
		o.opt.Report(Event{Kind: kind, Text: text, At: o.now()})
	}
}

func (o *observation) pause(d time.Duration) {
	_ = o.opt.Sleep(o.ctx, d)
}

func startedSuffix(p Process, now time.Time) string {
	if text := startedText(p, now); text != "" {
		return ", gestartet " + text
	}
	return ""
}
