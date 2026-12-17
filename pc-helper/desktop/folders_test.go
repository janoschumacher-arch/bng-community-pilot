package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"bngpilot/pc-helper/internal/clientapp"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func TestFolderPicker(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := &Bridge{ctx: ctx, controller: &clientapp.Controller{}}
	path := filepath.Join(t.TempDir(), "new")
	var called int
	pick := func(ctx context.Context, options wailsruntime.OpenDialogOptions) (string, error) {
		called++
		if options.Title != "Choose a folder" || options.DefaultDirectory != "" {
			t.Fatal("unexpected picker options")
		}
		switch called {
		case 1:
			return "", nil
		case 2:
			return "", errors.New("private detail")
		}
		return path, nil
	}
	if r := b.pickGameFolder("Choose a folder", pick); !r.Cancelled || r.Error != "" || len(r.Folders) > 0 {
		t.Fatal("cancel changed selection")
	}
	if r := b.pickGameFolder("Choose a folder", pick); r.Error != "unavailable" || len(r.Folders) > 0 {
		t.Fatal("picker leaked a raw error")
	}
	if r := b.pickGameFolder("Choose a folder", pick); len(r.Folders) != 1 || r.Folders[0].Path != path || r.Folders[0].Status != "missing" {
		t.Fatal("picker skipped inspection")
	}
	b.picker.Lock()
	if r := b.pickGameFolder("Choose a folder", pick); r.Error == "" {
		t.Fatal("reentrant dialog")
	}
	b.picker.Unlock()
	cancel()
	if r := b.pickGameFolder("Choose a folder", pick); r.Error == "" || called != 3 {
		t.Fatal("dialog after shutdown")
	}
}
