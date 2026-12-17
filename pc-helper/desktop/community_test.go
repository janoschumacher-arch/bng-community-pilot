package main

import (
	"bngpilot/pc-helper/internal/netmenu"
	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/report"
	"github.com/wailsapp/wails/v2/pkg/options"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mockDesktop(t *testing.T, check func(*Bridge, *options.App), args ...string) {
	t.Helper()
	old := wailsRun
	defer func() { wailsRun = old }()
	wailsRun = func(opts *options.App) error { check(opts.Bind[0].(*Bridge), opts); return nil }
	if err := runDesktop(args...); err != nil {
		t.Fatal(err)
	}
}
func TestCommunityStart(t *testing.T) {
	// Stop before Wails startup or any network operations. Never use this
	// environment to start a webview, restore an account or connect to a lobby.
	for _, env := range os.Environ() {
		k, _, _ := strings.Cut(env, "=")
		if strings.HasPrefix(strings.ToUpper(k), "BNG_") {
			v := os.Getenv(k)
			t.Cleanup(func() { os.Setenv(k, v) })
			os.Unsetenv(k)
		}
	}
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	old := filepath.Join(root, "BnG-Pilot", "Community-0.2.45", "Live", "reports.json")
	if err := os.MkdirAll(filepath.Dir(old), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, local := range []bool{false, true, false} {
		var args []string
		profile, endpoint := "Live", "https://worms2.jajobeja.cloud"
		if local {
			args = []string{"--local"}
			profile, endpoint = "Local-8788", "http://127.0.0.1:8788"
		}
		dir := filepath.Join(root, "BnG-Pilot", "Community-Pilot", profile)
		mockDesktop(t, func(b *Bridge, opts *options.App) {
			if opts.Title != pilotTitle || opts.Windows.WebviewUserDataPath != filepath.Join(dir, "WebView2") || b.livePortal == local || b.Snapshot().Auth.Portal != endpoint || b.stateDir != dir || b.Snapshot().Auth.SignedIn {
				t.Fatal("profile mismatch")
			}
			s := b.Network(netmenu.Command{Action: "snapshot"})
			if s.LocalOnly != local || s.Lobby.Connected || s.Lobby.Connecting || s.Lobby.Reconnecting || !strings.Contains(b.StartGame().Error, "deaktiviert") {
				t.Fatal("unsafe startup")
			}
		}, args...)
		lock, err := report.AcquireProcessLock(filepath.Join(dir, "reports.lock"))
		if err != nil {
			t.Fatal(err)
		}
		if err := lock.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if data, err := os.ReadFile(old); err != nil || string(data) != "pending" {
		t.Fatal("preview changed")
	}
}

func TestCommunityIsolation(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	for _, args := range [][]string{{"--online"}, {"--live-portal"}, {"--local", "--online"}, {"--portal=https://invalid.example"}} {
		if _, _, err := desktopEnvironment(args...); err == nil {
			t.Error("unknown argument")
		}
	}
	for _, port := range []string{"0", "-1", "01", "65536", "host", "localhost:1", "8080/", "8788?x=1", "8788@outside.invalid", " 8788"} {
		t.Setenv("BNG_COMMUNITY_PORT", port)
		if _, _, err := desktopEnvironment("--local"); err == nil {
			t.Error("unsafe test port")
		}
	}
	t.Setenv("BNG_COMMUNITY_PORT", "9876")
	if _, _, err := desktopEnvironment(); err == nil {
		t.Fatal("test environment accepted for public session")
	}
	if a, dir, err := desktopEnvironment("--local"); err != nil || a != "http://127.0.0.1:9876" || filepath.Base(dir) != "Local-9876" {
		t.Fatal("test target")
	}
	t.Setenv("LOCALAPPDATA", "")
	if _, _, err := desktopEnvironment("--local"); err == nil {
		t.Fatal("absent profile")
	}
}

func TestPortalHealth(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	n := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || r.Method != "GET" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected request")
			w.WriteHeader(403)
			return
		}
		n++
		switch n {
		case 1:
			http.Redirect(w, r, "/forbidden", 302)
		case 2:
			w.WriteHeader(503)
		case 3:
			w.Write([]byte(strings.Repeat(" ", 4096) + `{"status":"ok"}`))
		case 4:
			w.Write([]byte(`{"status":"ok"} trailing`))
		default:
			w.Write([]byte(`{"status":"ok"}`))
		}
	}))
	defer server.Close()
	t.Setenv("BNG_COMMUNITY_PORT", strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	mockDesktop(t, func(b *Bridge, _ *options.App) {
		for _, want := range []string{"unavailable", "unavailable", "unavailable", "unavailable", "online"} {
			if b.PortalStatus().Status != want {
				t.Fatal("health or retry")
			}
		}
		server.Close()
		if b.PortalStatus().Status != "offline" {
			t.Fatal("failed to detect outage")
		}
	}, "--local")
}
func TestLocalPortalRequest(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/client/community" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected portal request")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{\"action\":\"capabilities\",\"communityApi\":1}"))
	}))
	defer server.Close()
	t.Setenv("BNG_COMMUNITY_PORT", strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	original := wailsRun
	t.Cleanup(func() { wailsRun = original })
	wailsRun = func(opts *options.App) error {
		b := opts.Bind[0].(*Bridge)
		if b.livePortal {
			t.Fatal("unexpected portal selection")
		}
		reply := b.Community(portal.CommunityRequest{Action: "capabilities"})
		if reply.Error != "" || reply.Data.Version != 1 {
			t.Fatalf("local portal failed %v", reply.Error)
		}
		return nil
	}
	if err := runDesktop("--local"); err != nil {
		t.Fatal(err)
	}
}
