package report

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ErrProcessLocked means another helper process currently owns the writable
// report workflow. The lock file is never used as stale ownership evidence:
// the operating system holds and releases the actual lock.
var ErrProcessLocked = errors.New("Der Meldungszustand wird bereits von einem anderen PC-Hilfsprogramm verwendet. Beende zuerst den anderen Desktop-Client oder die andere CLI.")

// ProcessLock excludes CLI/Desktop writers across operating-system processes.
// Closing the file releases the lock; process termination does so automatically.
type ProcessLock struct {
	file      *os.File
	closeOnce sync.Once
	closeErr  error
}

// AcquireProcessLock opens path and takes its non-blocking exclusive OS lock.
// The file remains in place after release, avoiding delete/recreate races.
func AcquireProcessLock(path string) (*ProcessLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, errors.New("Der Ordner für die prozessübergreifende Meldungssperre konnte nicht erstellt werden.")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, errors.New("Die prozessübergreifende Meldungssperre konnte nicht geöffnet werden.")
	}
	if err := lockProcessFile(file); err != nil {
		_ = file.Close()
		if errors.Is(err, errProcessFileBusy) {
			return nil, ErrProcessLocked
		}
		return nil, fmt.Errorf("Die prozessübergreifende Meldungssperre konnte nicht aktiviert werden: %w", err)
	}
	return &ProcessLock{file: file}, nil
}

// Close unlocks and closes the OS handle. It is safe to call more than once.
func (l *ProcessLock) Close() error {
	if l == nil {
		return nil
	}
	l.closeOnce.Do(func() {
		unlockErr := unlockProcessFile(l.file)
		closeErr := l.file.Close()
		if unlockErr != nil {
			l.closeErr = errors.New("Die prozessübergreifende Meldungssperre konnte nicht freigegeben werden.")
		} else if closeErr != nil {
			l.closeErr = errors.New("Die Sperrendatei konnte nicht geschlossen werden.")
		}
	})
	return l.closeErr
}
