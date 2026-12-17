package watch

import (
	"path/filepath"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/w2file"
)

// Launch comes directly from the owner of the new game process. Exit sends
// exactly one bool after Wait, independently of the menu's own completion
// channel. No interface to the browser, lobby or portal can supply this data.
type Launch struct {
	PID      int
	Created  time.Time
	GameHash [32]byte
	Exit     <-chan bool
}

func (l Launch) valid() bool {
	return l.PID > 0 && !l.Created.IsZero() && l.Exit != nil && l.GameHash != [32]byte{}
}

func (l Launch) matches(p Process, folder string) bool {
	// Windows FILETIME has 100 ns ticks. CIM reports whole microseconds.
	start, err := time.Parse(time.RFC3339Nano, p.Started)
	return err == nil && p.PID == l.PID && start.UnixMicro() == l.Created.UnixMicro() &&
		p.Path != "" && strings.EqualFold(filepath.Clean(p.Path), filepath.Join(folder, "worms2.exe"))
}

// Baseline and launch are separate transitions. During the gap there is no
// intended process yet. In particular, do not adopt a different process that
// happened to start between two polls.
func (o *observation) awaitLaunch() error {
	o.arm()
	select {
	case <-o.ctx.Done():
		return o.ctx.Err()
	case launch, ok := <-o.opt.Launched:
		if !ok || !launch.valid() {
			o.fail(w2file.ReasonAmbiguousProcess, "Der Start des eigenen Spiels konnte nicht eindeutig bestätigt werden.")
			return nil
		}
		o.launch = &launch
		return nil
	}
}

// confirmExit checks the launcher's actual exit result. A successful poll
// alone cannot establish a clean exit. A live stable result remains allowed.
func (o *observation) confirmExit(wait bool) (bool, error) {
	if o.launch == nil {
		return false, nil
	}
	var timeout <-chan time.Time
	if wait {
		timer := time.NewTimer(o.opt.SettleLimit)
		defer timer.Stop()
		timeout = timer.C
	} else {
		select {
		case success := <-o.launch.Exit:
			if !success {
				return o.fail(w2file.ReasonAmbiguousProcess, "Das gestartete Spiel wurde mit einem Fehler beendet.")
			}
			return false, nil
		default:
			return false, nil
		}
	}
	select {
	case <-o.ctx.Done():
		return true, o.ctx.Err()
	case success := <-o.launch.Exit:
		if !success {
			return o.fail(w2file.ReasonAmbiguousProcess, "Das gestartete Spiel wurde mit einem Fehler beendet.")
		}
	case <-timeout:
		return o.fail(w2file.ReasonAmbiguousProcess, "Das Ende des gestarteten Spiels ist nicht bestätigt.")
	}
	return false, nil
}
