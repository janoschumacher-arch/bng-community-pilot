package main

import (
	"context"
	"time"

	"bngpilot/pc-helper/internal/library"
)

type draftPreview struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func (b *Bridge) LibraryPreviewMap(level library.Level) library.MapPreview {
	return b.runDraft(func(ctx context.Context) library.MapPreview {
		store := b.localLibrary()
		result := store.PreviewMap(ctx, level)
		if store != b.localLibrary() {
			return library.MapPreview{Error: "Die Installation hat sich geändert. Öffne die Karte erneut."}
		}
		return result
	})
}

// The generator only sees the selected installation and the private state.
// Never hold the bridge lock during disk or process work.
func (b *Bridge) runDraft(render func(context.Context) library.MapPreview) library.MapPreview {
	b.mu.Lock()
	if b.ctx == nil || b.ctx.Err() != nil || b.draft != nil {
		b.mu.Unlock()
		return library.MapPreview{Error: "Die Vorschau ist gerade nicht verfügbar."}
	}
	ctx, cancel := context.WithTimeout(b.ctx, 25*time.Second)
	job := &draftPreview{cancel: cancel, done: make(chan struct{})}
	b.draft = job
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		cancel()
		b.draft = nil
		close(job.done)
		b.mu.Unlock()
	}()
	result := render(ctx)
	if ctx.Err() != nil {
		return library.MapPreview{Error: "Die Vorschau wurde abgebrochen. Du kannst weiterzeichnen."}
	}
	return result
}

// Wait for the temporary directory to be released before acknowledging
// cancellation. The editor may then request a preview of a new drawing.
func (b *Bridge) LibraryCancelPreview() {
	b.mu.RLock()
	job := b.draft
	b.mu.RUnlock()
	if job != nil {
		job.cancel()
		<-job.done
	}
}
