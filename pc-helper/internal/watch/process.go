package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ErrUnsupported is returned where the game processes cannot be queried.
var ErrUnsupported = errors.New("die Beobachtung des Spiels braucht Windows und PowerShell")

// Process is one running game process as Windows reports it.
type Process struct {
	PID     int    `json:"pid"`
	Path    string `json:"path"`    // executable; empty when Windows does not reveal it
	Started string `json:"started"` // creation time as reported; required for identity
}

// ProcessLister lists the running game processes. Windows uses a fresh process
// snapshot and queries identities through PowerShell when needed.
type ProcessLister interface {
	Running(ctx context.Context) ([]Process, error)
}

type processJSON struct {
	PID     *int   `json:"pid"`
	Path    string `json:"path"`
	Started string `json:"started"`
}

// parseProcesses reads what the PowerShell query prints: one JSON array, a
// single object, or nothing at all when no game runs.
func parseProcesses(output []byte) ([]Process, error) {
	// The console encoding may start its output with a byte order mark.
	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(output)), "\uFEFF"))
	if text == "" || text == "null" {
		return nil, nil
	}
	var raw []processJSON
	if strings.HasPrefix(text, "[") {
		if err := json.Unmarshal([]byte(text), &raw); err != nil {
			return nil, fmt.Errorf("Prozessliste unverständlich: %w", err)
		}
	} else if strings.HasPrefix(text, "{") {
		var single processJSON
		if err := json.Unmarshal([]byte(text), &single); err != nil {
			return nil, fmt.Errorf("Prozessliste unverständlich: %w", err)
		}
		raw = append(raw, single)
	} else {
		return nil, fmt.Errorf("Prozessliste unverständlich: %q", shorten(text))
	}
	procs := make([]Process, 0, len(raw))
	for _, p := range raw {
		if p.PID == nil {
			return nil, fmt.Errorf("Prozessliste unverständlich: ein Eintrag ohne Prozessnummer")
		}
		if *p.PID > 0 {
			procs = append(procs, Process{PID: *p.PID, Path: strings.TrimSpace(p.Path), Started: p.Started})
		}
	}
	sort.Slice(procs, func(i, j int) bool { return procs[i].PID < procs[j].PID })
	return procs, nil
}

func shorten(text string) string {
	if len(text) > 60 {
		return text[:60] + "…"
	}
	return text
}

// identifiable reports whether a process has a reliable PID+creation-time
// identity. An empty timestamp must never degrade identity to the PID alone.
func identifiable(p Process) bool {
	return p.PID > 0 && strings.TrimSpace(p.Started) != ""
}

// sameProcess reports whether both entries describe the same process. The
// creation time is compared as text: it only has to stay the same, its
// timezone reading does not matter here.
func sameProcess(a, b Process) bool {
	return identifiable(a) && identifiable(b) && a.PID == b.PID && a.Started == b.Started
}

// sameFolder reports whether an executable lies in the selected game folder.
// Windows paths do not differ by letter case.
func sameFolder(executable, folder string) bool {
	if executable == "" {
		return true
	}
	return strings.EqualFold(filepath.Clean(filepath.Dir(executable)), filepath.Clean(folder))
}

// startedText makes the reported creation time readable when it parses.
func startedText(p Process, now time.Time) string {
	if p.Started == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, p.Started); err == nil {
			return t.Local().Format("15:04:05")
		}
	}
	return ""
}
