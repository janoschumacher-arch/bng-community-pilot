//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package report

import (
	"errors"
	"os"
)

var errProcessFileBusy = errors.New("Meldungssperre ist belegt")

func lockProcessFile(*os.File) error {
	return errors.New("prozessübergreifende Dateisperren werden auf diesem System nicht unterstützt")
}

func unlockProcessFile(*os.File) error { return nil }
