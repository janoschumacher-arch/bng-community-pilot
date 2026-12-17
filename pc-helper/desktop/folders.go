package main

import (
	"context"
	"strings"

	"bngpilot/pc-helper/internal/clientapp"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (b *Bridge) FindGameFolders() clientapp.FolderSearch {
	return b.controller.FindGameFolders()
}

func (b *Bridge) InspectGameFolder(path string) clientapp.FolderSearch {
	return b.controller.InspectGameFolder(path)
}

// A cancelled picker leaves both the editor and the saved profile untouched.
func (b *Bridge) BrowseGameFolder(title string) clientapp.FolderSearch {
	return b.pickGameFolder(title, wailsruntime.OpenDirectoryDialog)
}

func (b *Bridge) pickGameFolder(title string, open func(context.Context, wailsruntime.OpenDialogOptions) (string, error)) clientapp.FolderSearch {
	failed := clientapp.FolderSearch{Error: "unavailable"}
	if !b.picker.TryLock() {
		return failed
	}
	defer b.picker.Unlock()
	b.mu.RLock()
	ctx := b.ctx
	b.mu.RUnlock()
	if ctx == nil || ctx.Err() != nil || len(title) > 300 || strings.ContainsAny(title, "\r\n\x00") {
		return failed
	}
	path, err := open(ctx, wailsruntime.OpenDialogOptions{Title: title})
	if err != nil || ctx.Err() != nil {
		return failed
	}
	if path == "" {
		return clientapp.FolderSearch{Cancelled: true}
	}
	return b.InspectGameFolder(path)
}
