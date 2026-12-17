package main

import (
	"errors"
	"os"

	"bngpilot/pc-helper/internal/report"
)

func startupErrorText(err error) string {
	if errors.Is(err, report.ErrProcessLocked) {
		return report.ErrProcessLocked.Error()
	}
	// Raw startup errors can contain paths or adapter diagnostics. Only the
	// known lock error is safe enough to show verbatim to the native UI.
	return "Der BnG-Pilot-Desktop konnte nicht gestartet werden. Prüfe die lokale Konfiguration und die Portalverbindung und versuche es erneut."
}

func fatalDesktop(err error) {
	showStartupError(startupErrorText(err))
	os.Exit(1)
}
