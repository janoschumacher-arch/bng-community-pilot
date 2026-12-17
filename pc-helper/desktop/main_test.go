package main

import (
	"errors"

	"strings"
	"testing"

	"bngpilot/pc-helper/internal/report"
)

func TestStartupErrorTextIsVisibleForSecondInstanceAndHidesDiagnostics(t *testing.T) {
	if got := startupErrorText(report.ErrProcessLocked); !strings.Contains(got, "anderen Desktop-Client") {
		t.Fatalf("Zweitinstanzmeldung = %q", got)
	}
	secret := "token-and-C:/private/path"
	if got := startupErrorText(errors.New(secret)); strings.Contains(got, secret) || strings.Contains(got, "private") {
		t.Fatalf("Startdiagnose verrät Details: %q", got)
	}
}

func TestProtectRoundOnWindowClose(t *testing.T) {
	for _, phase := range []string{"starting", "playing", "finishing"} {
		if !protectRound(phase) {
			t.Errorf("unprotected %s", phase)
		}
	}
	for _, phase := range []string{"idle", "preparing", "setup"} {
		if protectRound(phase) {
			t.Errorf("prevented normal close in %s", phase)
		}
	}
}
