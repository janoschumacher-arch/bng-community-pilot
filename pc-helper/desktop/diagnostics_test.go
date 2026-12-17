package main

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"bngpilot/pc-helper/internal/clientapp"
	"bngpilot/pc-helper/internal/lobby"
	"bngpilot/pc-helper/internal/netmenu"
)

func TestDiagnosticSafeBridge(t *testing.T) {
	b := &Bridge{stateDir: t.TempDir(), ctx: context.Background()}
	b.startDiagnostics()
	defer b.stopDiagnostics()
	sentinels := []string{"Authorization: Bearer SYNTH-TOKEN", "Cookie: SYNTH-COOKIE", "SYNTH-CODE", "SYNTH-IPCDATA", "192.0.2.2", `C:\Users\SyntheticProfile`, "SYNTH-PLAYER", "SYNTH-ROOM", "SYNTH-CHAT", b.stateDir}
	unsafe := strings.Join(sentinels, "\n")
	b.observeClient(clientapp.Snapshot{Auth: clientapp.AuthView{Player: sentinels[6], Portal: sentinels[4], SessionIssue: unsafe}, Status: unsafe, Error: unsafe})
	s := netmenu.Snapshot{Phase: unsafe, Error: unsafe, Status: unsafe, Lobby: lobby.Snapshot{
		Server: sentinels[4], Nickname: sentinels[6], RoomName: sentinels[7], Error: unsafe,
		Guard: map[string]lobby.GuardStatus{sentinels[4]: {Code: unsafe, Failures: 456}},
		Chat:  []lobby.ChatMessage{{Sender: sentinels[6], Text: sentinels[8]}},
	}}
	b.observeNetwork(s)
	s.Lobby.Connected = true
	s.Lobby.RoomID = 7
	s.Lobby.Guard[s.Lobby.Server] = lobby.GuardStatus{Code: "timeout", Failures: 2}
	for _, phase := range []string{"preparing", "setup", "starting", "playing", "finishing", "idle"} {
		s.Phase = phase
		b.observeNetwork(s)
	}
	b.observePortal(503, false)
	b.observePortal(123456, false)
	p := b.DiagnosticPreview()
	if p.Error != "" || p.Preview == "" {
		t.Fatal("preview", p.Error)
	}
	check := func(body string) {
		t.Helper()
		for _, s := range sentinels {
			if strings.Contains(body, s) {
				t.Fatal("private data found")
			}
		}
	}
	check(p.Preview)
	for _, expected := range []string{pilotVersion, pilotBuild, "session_error", "network_error", "other", "timeout", "preparing", "room_joined", "playing", "portal_unavailable", "503"} {
		if !strings.Contains(p.Preview, expected) {
			t.Fatalf("missing %q", expected)
		}
	}
	raw, err := os.ReadFile(filepath.Join(b.stateDir, "diagnostics", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	check(string(raw))
	target := filepath.Join(t.TempDir(), "pilot.zip")
	choose := func(ctx context.Context, options wailsruntime.SaveDialogOptions) (string, error) {
		if ctx != b.ctx || options.Title != "Save" || !strings.HasSuffix(options.DefaultFilename, ".zip") || len(options.Filters) != 1 || options.Filters[0].Pattern != "*.zip" {
			t.Fatal("unsafe dialog options")
		}
		if b.ClearDiagnostics().Error != "unavailable" {
			t.Fatal("draft changed while picking destination")
		}
		return target, nil
	}
	if got := b.saveDiagnostics("Save", func(context.Context, wailsruntime.SaveDialogOptions) (string, error) { return "", errors.New(unsafe) }); got.Error != "save" || got.Preview != "" {
		t.Fatal("unfiltered native error")
	}
	if got := b.saveDiagnostics("Save", func(context.Context, wailsruntime.SaveDialogOptions) (string, error) { return "", nil }); !got.Cancelled {
		t.Fatal("cancel")
	}
	if got := b.saveDiagnostics("Save", choose); !got.Saved {
		t.Fatal("save", got.Error)
	}
	if got := b.saveDiagnostics("Save", choose); got.Error != "preview" {
		t.Fatal("stale draft")
	}
	f, err := zip.OpenReader(target)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, item := range f.File {
		src, err := item.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(src)
		src.Close()
		if err != nil {
			t.Fatal(err)
		}
		check(string(data))
	}
	if got := b.DiagnosticPreview(); got.Error != "" {
		t.Fatal("refresh", got.Error)
	}
	if got := b.ClearDiagnostics(); !got.Cleared {
		t.Fatal("clear", got.Error)
	}
	if got := b.saveDiagnostics("Save", choose); got.Error != "preview" {
		t.Fatal("draft survived deletion")
	}
}

func TestDiagnosticUnavailable(t *testing.T) {
	b := &Bridge{}
	b.observePortal(0, false)
	b.observeNetwork(netmenu.Snapshot{})
	if b.DiagnosticPreview().Error != "unavailable" || b.ClearDiagnostics().Error != "delete" || b.SaveDiagnostics("Save").Error != "preview" {
		t.Fatal("missing profile did not fail safely")
	}
}
