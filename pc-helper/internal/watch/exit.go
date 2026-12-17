package watch

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// WaitForExit waits until the exact PID and creation-time identity disappears.
// A process without that identity is rejected. Another process, including one
// reusing the PID, does not keep the wait alive.
// Process query failures use the same bounded tolerance as Run. It never
// terminates or otherwise controls the game process.
func WaitForExit(ctx context.Context, process Process, lister ProcessLister, opt Options) error {
	if lister == nil {
		return errors.New("Ohne Prozessbeobachtung kann nicht auf das Spielende gewartet werden.")
	}
	if !identifiable(process) {
		return errors.New("Der beobachtete Prozess hat keine Startzeit; seine Identität ist nicht zuverlässig genug, um auf sein Ende zu warten.")
	}
	o := opt.withDefaults()
	failures := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		procs, err := lister.Running(ctx)
		if err != nil {
			if errors.Is(err, ErrUnsupported) {
				return fmt.Errorf("Die Spielprozesse lassen sich hier nicht abfragen: %w", err)
			}
			failures++
			if failures >= o.ErrorLimit {
				return fmt.Errorf("Die Spielprozesse konnten mehrfach nicht abgefragt werden: %w", err)
			}
		} else {
			failures = 0
			for _, candidate := range procs {
				if candidate.PID == process.PID && strings.TrimSpace(candidate.Started) == "" {
					return fmt.Errorf("Windows meldet für Prozess %d keine Startzeit mehr; das Ende des ursprünglichen Spielprozesses ist nicht sicher feststellbar", process.PID)
				}
			}
			found := false
			for _, candidate := range procs {
				if sameProcess(process, candidate) {
					found = true
					break
				}
			}
			if !found {
				return nil
			}
		}
		if err := o.Sleep(ctx, o.Poll); err != nil {
			return err
		}
	}
}
