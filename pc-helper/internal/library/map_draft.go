package library

import (
	"context"
	"errors"
	"runtime"
	"slices"

	"bngpilot/pc-helper/internal/pregame"
	"bngpilot/pc-helper/internal/roundpc"
)

// MapPreview exposes no filenames, generator output or local paths.
type MapPreview struct {
	Image string `json:"image"`
	Error string `json:"error"`
}

type draftGenerator func(context.Context, string, string, roundpc.Terrain) ([]byte, error)

type draftSource struct {
	game, root string
}

// The draft belongs to the complete map selection, even if the editor was
// opened from an existing private level. Its proposed name is irrelevant.
func (s Store) draftSource(l Level) (draftSource, error) {
	// Check the selected paths before Store.open resolves aliases. A UNC
	// share or a redirected directory is never a source for a local preview.
	if !roundpc.PreviewDirectory(s.GameFolder) {
		return draftSource{}, errInstall
	}
	if !roundpc.PreviewDirectory(s.StateDir) {
		return draftSource{}, errProfile
	}
	mu.Lock()
	defer mu.Unlock()
	p, err := s.open()
	if err != nil {
		return draftSource{}, err
	}
	if err := p.load(); err != nil {
		return draftSource{}, err
	}
	if l.Revision != p.view.MapRevision {
		return draftSource{}, errConflict
	}
	if !slices.Contains(p.view.Themes, l.Theme) || !slices.Contains(p.view.Waters, l.Water) {
		return draftSource{}, errors.New("Dieses Gelände oder Wasser fehlt in der Installation.")
	}
	return draftSource{game: p.game, root: p.root}, nil
}

// PreviewMap checks a drawing without saving a LEV or replacing any backup.
func (s Store) PreviewMap(ctx context.Context, l Level) MapPreview {
	if runtime.GOOS != "windows" {
		return MapPreview{Error: "Die Kartenvorschau ist nur unter Windows verfügbar."}
	}
	return s.previewMap(ctx, l, roundpc.GeneratePreview)
}

func (s Store) previewMap(ctx context.Context, l Level, generate draftGenerator) MapPreview {
	const cancelled = "Die Kartenvorschau wurde abgebrochen."
	if ctx.Err() != nil {
		return MapPreview{Error: cancelled}
	}
	source, err := s.draftSource(l)
	if err != nil {
		return MapPreview{Error: err.Error()}
	}
	l.Name = "Vorschau"
	raw, err := pack(l)
	if err != nil {
		return MapPreview{Error: err.Error()}
	}
	input, err := pregame.DecodeTerrain(raw)
	if err != nil {
		return MapPreview{Error: errMask.Error()}
	}
	work, ok := input.CloneForPreview()
	if !ok || len(work.Grafitti) == 0 {
		return MapPreview{Error: errMask.Error()}
	}
	if ctx.Err() != nil {
		return MapPreview{Error: cancelled}
	}
	// GeneratePreview owns a unique job directory below this private root.
	// It rechecks the generator and the selected media after generation.
	// No library lock is held while the external tool runs.
	root, err := ensureSubdir(source.root, "previews")
	if err != nil {
		return MapPreview{Error: errProfile.Error()}
	}
	land, err := generate(ctx, source.game, root, roundpc.Terrain(work))
	if ctx.Err() != nil {
		return MapPreview{Error: cancelled}
	}
	if err != nil {
		return MapPreview{Error: "Der lokale Kartengenerator konnte die Vorschau nicht erstellen."}
	}
	// Render only the checked final collision mask, never the drawing or
	// the second mask from LAND. Keep the untouched input for validation.
	mask, err := roundpc.LandMask(land, roundpc.Terrain(input))
	if err != nil {
		return MapPreview{Error: "Die erzeugte Landschaft enthält keine gültige Kartenvorschau."}
	}
	image := pregame.PreviewMask(mask)
	if image == "" {
		return MapPreview{Error: "Die Kartenvorschau konnte nicht dargestellt werden."}
	}
	if current, err := s.draftSource(l); err != nil || current != source {
		return MapPreview{Error: errConflict.Error()}
	}
	if ctx.Err() != nil {
		return MapPreview{Error: cancelled}
	}
	return MapPreview{Image: image}
}
