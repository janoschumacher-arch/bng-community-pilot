package main

import (
	"os"
	"testing"

	"bngpilot/pc-helper/internal/clientapp"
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
				// Exercise the same typed requests that the two Wails buttons send.
				s = b.StartSeek(clientapp.OwnSeekRequest{Mode: "bng", Server: "FRAG_NET", Room: "Cups1", BestOf: 1,
					AccountRevision: s.Auth.AccountRevision, OwnSeekRevision: s.OwnSeekRevision})
				if s.Error != "" || s.OwnSeek == nil || s.OwnSeek.Room != "Cups1" || s.OwnSeek.Mode != "bng" {
					t.Fatal("start own search")
				}
				s = b.StopSeek(clientapp.OwnSeekRequest{Previous: s.OwnSeek, AccountRevision: s.Auth.AccountRevision,
					OwnSeekRevision: s.OwnSeekRevision})
				if s.Error != "" || s.OwnSeek != nil {
					t.Fatal("withdraw own search")
				}
			case 1:
				if s = b.Logout(); s.Error != "" || s.Auth.SignedIn {
					t.Fatal("sign out")
				}
			}
		}, "--local")
	}
}
