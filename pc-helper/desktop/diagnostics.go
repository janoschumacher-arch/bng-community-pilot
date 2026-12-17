package main

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"bngpilot/pc-helper/internal/clientapp"
	"bngpilot/pc-helper/internal/diagnostics"
	"bngpilot/pc-helper/internal/netmenu"
)

type pilotDiagnostics struct {
	recorder atomic.Pointer[diagnostics.Recorder]
	// Disk access and the native save dialog never own the state transition lock.
	changes                          sync.Mutex
	lastLobby, lastPhase, lastClient diagnostics.Event
	export                           sync.Mutex
	draft                            *diagnostics.Package
}

func (b *Bridge) startDiagnostics() {
	b.diag.recorder.Store(diagnostics.Start(b.stateDir))
}

func (b *Bridge) stopDiagnostics() {
	if r := b.diag.recorder.Swap(nil); r != nil {
		r.Close()
	}
}

func (b *Bridge) observePortal(httpStatus int, available bool) {
	kind := "portal_unavailable"
	if available {
		kind = "portal_ready"
	}
	if httpStatus < 100 || httpStatus > 599 {
		httpStatus = 0
	}
	b.diag.recorder.Load().Record(diagnostics.Event{Kind: kind, HTTPStatus: httpStatus})
}

func (d *pilotDiagnostics) change(previous *diagnostics.Event, e diagnostics.Event) {
	d.changes.Lock()
	defer d.changes.Unlock()
	if r := d.recorder.Load(); r != nil && *previous != e {
		*previous = e
		r.Record(e)
	}
}

func (b *Bridge) observeClient(s clientapp.Snapshot) {
	kind := "signed_out"
	switch {
	case s.Auth.SessionIssue != "":
		kind = "session_error"
	case s.Error != "":
		kind = "client_error"
	case s.Auth.SignedIn:
		kind = "signed_in"
	}
	b.diag.change(&b.diag.lastClient, diagnostics.Event{Kind: kind})
}

// Only copy known transitions. Even a malformed or future phase, a raw
// third-party error, or an unexpected server label must never be recorded.
func (b *Bridge) observeNetwork(s netmenu.Snapshot) {
	lobby := diagnostics.Event{Kind: "lobby_offline"}
	switch {
	case s.Lobby.Reconnecting:
		lobby.Kind = "lobby_retry"
	case s.Lobby.Connecting:
		lobby.Kind = "lobby_connecting"
	case s.Lobby.Connected && s.Lobby.RoomID != 0:
		lobby.Kind = "room_joined"
	case s.Lobby.Connected:
		lobby.Kind = "lobby_connected"
	}
	if guard, ok := s.Lobby.Guard[s.Lobby.Server]; ok {
		lobby.Retries = min(99, max(0, guard.Failures))
		switch guard.Code {
		case "name_busy", "refused", "protocol", "timeout", "dns", "eof", "connection", "limit":
			lobby.Reason = guard.Code
		case "":
		default:
			lobby.Reason = "other"
		}
	}
	b.diag.change(&b.diag.lastLobby, lobby)
	phase := diagnostics.Event{Kind: "network_error"}
	switch s.Phase {
	case "idle", "preparing", "setup", "starting", "playing", "finishing":
		phase.Kind = s.Phase
		if s.Phase == "idle" && s.Result != nil {
			phase.Kind = "returned"
		}
	default:
		phase.Reason = "other"
	}
	if s.Error != "" || s.Lobby.Error != "" {
		phase.Reason = "other"
	}
	b.diag.change(&b.diag.lastPhase, phase)
}

type DiagnosticReply struct {
	Preview   string `json:"preview"`
	Error     string `json:"error,omitempty"`
	Saved     bool   `json:"saved,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
	Cleared   bool   `json:"cleared,omitempty"`
}

func (b *Bridge) DiagnosticPreview() DiagnosticReply {
	d := &b.diag
	if !d.export.TryLock() {
		return DiagnosticReply{Error: "unavailable"}
	}
	defer d.export.Unlock()
	d.draft = d.recorder.Load().Prepare(pilotVersion, pilotBuild)
	if d.draft == nil {
		return DiagnosticReply{Error: "unavailable"}
	}
	return DiagnosticReply{Preview: d.draft.Preview}
}

func (b *Bridge) SaveDiagnostics(title string) DiagnosticReply {
	return b.saveDiagnostics(title, wailsruntime.SaveFileDialog)
}

// JavaScript cannot specify a destination or any data to include. Only
// the native dialog can supply a path, and the preview is the sole source.
func (b *Bridge) saveDiagnostics(title string, pick func(context.Context, wailsruntime.SaveDialogOptions) (string, error)) DiagnosticReply {
	d := &b.diag
	if !d.export.TryLock() {
		return DiagnosticReply{Error: "unavailable"}
	}
	defer d.export.Unlock()
	if !d.draft.Valid() {
		d.draft = nil
		return DiagnosticReply{Error: "preview"}
	}
	if !b.picker.TryLock() {
		return DiagnosticReply{Error: "unavailable"}
	}
	defer b.picker.Unlock()
	b.mu.RLock()
	ctx := b.ctx
	b.mu.RUnlock()
	if ctx == nil || ctx.Err() != nil || len(title) > 300 || strings.ContainsAny(title, "\r\n\x00") {
		return DiagnosticReply{Error: "unavailable"}
	}
	path, err := pick(ctx, wailsruntime.SaveDialogOptions{
		Title:           title,
		DefaultFilename: "BnG-Community-Pilot-" + pilotVersion + "-" + pilotBuild + "-diagnostics.zip",
		Filters:         []wailsruntime.FileFilter{{DisplayName: "ZIP", Pattern: "*.zip"}},
	})
	if err != nil || ctx.Err() != nil {
		return DiagnosticReply{Error: "save"}
	}
	if path == "" {
		return DiagnosticReply{Cancelled: true}
	}
	if !d.draft.Valid() {
		d.draft = nil
		return DiagnosticReply{Error: "preview"}
	}
	if !d.draft.Save(path, b.stateDir) {
		return DiagnosticReply{Error: "save"}
	}
	d.draft = nil
	return DiagnosticReply{Saved: true}
}

func (b *Bridge) ClearDiagnostics() DiagnosticReply {
	d := &b.diag
	if !d.export.TryLock() {
		return DiagnosticReply{Error: "unavailable"}
	}
	defer d.export.Unlock()
	d.draft = nil
	if !d.recorder.Load().Clear() {
		return DiagnosticReply{Error: "delete"}
	}
	return DiagnosticReply{Cleared: true}
}
