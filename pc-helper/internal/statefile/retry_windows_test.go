package statefile

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestSharingRetryChecksRevisionBeforeNextOperation(t *testing.T) {
	target := filepath.Join(t.TempDir(), "state")
	if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, transient := range []error{syscall.ERROR_ACCESS_DENIED, syscall.Errno(32), syscall.Errno(33)} {
		t.Run(transient.Error(), func(t *testing.T) {
			checks, writes := 0, 0
			changed := errors.New("destination changed")
			err := retry(target, func() error {
				checks++
				if f, err := os.OpenFile(target, os.O_WRONLY, 0600); err == nil {
					f.Close()
					t.Fatal("in-place edit not blocked during validation")
				}
				if checks == 1 {
					return nil
				}
				return changed
			}, func() error {
				writes++
				return transient
			})
			if err != changed || checks != 2 || writes != 1 {
				t.Fatalf("stale write: checks %d, attempts %d, error %v", checks, writes, err)
			}
		})
	}
}

func TestSharingRetryStopsOnCheckFailureOrPermanentError(t *testing.T) {
	checks := 0
	target := filepath.Join(t.TempDir(), "missing")
	err := retry(target, func() error {
		checks++
		return syscall.ERROR_ACCESS_DENIED
	}, func() error {
		t.Fatal("attempt after invalid check")
		return nil
	})
	if checks != 1 || err != syscall.ERROR_ACCESS_DENIED {
		t.Fatal("retried the check")
	}
	writes := 0
	err = retry(target, nil, func() error {
		writes++
		return syscall.ERROR_FILE_NOT_FOUND
	})
	if err != syscall.ERROR_FILE_NOT_FOUND || writes != 1 {
		t.Fatal("retried a permanent error")
	}
}
