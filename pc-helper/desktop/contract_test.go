package main

import (
	"os"
	"testing"

	"bngpilot/pc-helper/internal/portal"
	"github.com/wailsapp/wails/v2/pkg/options"
)

// Opt in only via the disposable loopback contract harness. No fixture
// credentials in test output, command lines or persistent user profiles.
func TestPilotContract(t *testing.T) {
	code := os.Getenv("BNG_CONTRACT_CODE")
	if code == "" {
		t.Skip("requires an isolated loopback portal and a one-use account")
	}
	if os.Getenv("BNG_COMMUNITY_PORT") == "" {
		t.Fatal("missing loopback port")
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	for step := 0; step < 3; step++ {
		mockDesktop(t, func(b *Bridge, _ *options.App) {
			if b.livePortal || !b.network.Snapshot().LocalOnly {
				t.Fatal("isolation")
			}
			if b.PortalStatus().Status != "online" {
				t.Fatal("health")
			}
			s := b.Restore()
			if s.Error != "" || s.Auth.SignedIn != (step == 1) || s.Auth.Restored != (step == 1) {
				t.Fatalf("session at step %d", step)
			}
			switch step {
			case 0:
				caps := b.Community(portal.CommunityRequest{Action: "capabilities"})
				if caps.Error != "" || caps.Data.Version != 1 {
					t.Fatal("unsupported capabilities")
				}
				s = b.Login(code)
				if !s.Auth.SignedIn || s.Error != "" {
					t.Fatal("sign in")
				}
			case 1:
				if s = b.Logout(); s.Error != "" || s.Auth.SignedIn {
					t.Fatal("sign out")
				}
			}
		}, "--local")
	}
}
