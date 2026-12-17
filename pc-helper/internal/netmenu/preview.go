package netmenu

import (
	"bytes"
	"context"
	"time"

	"bngpilot/pc-helper/internal/pregame"
	"bngpilot/pc-helper/internal/roundpc"
)

// Owned by a single DirectPlay attempt. The menu loop selects the job and
// reads its result only after done closes. The worker never calls the UI.
type mapPreview struct {
	ctx      context.Context
	generate func(context.Context, roundpc.Terrain) ([]byte, error)
	job      *mapJob
	ready    <-chan struct{}
}

type mapJob struct {
	terrain pregame.Terrain
	cancel  context.CancelFunc
	done    chan struct{}
	image   string
	land    []byte
}

func (m *mapPreview) clear() {
	if m.job != nil {
		m.job.cancel()
		m.job, m.ready = nil, nil
	}
}

func (m *mapPreview) selectMap(t pregame.Terrain) {
	if m.job != nil && m.job.terrain.SamePreview(t) {
		return
	}
	m.clear()
	t, ok := t.CloneForPreview()
	if !ok || m.generate == nil || m.ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	j := &mapJob{terrain: t, cancel: cancel, done: make(chan struct{})}
	m.job, m.ready = j, j.done
	generate := m.generate
	go func() {
		defer close(j.done)
		defer cancel()
		// Collapse bursts of settings messages before starting LANDGEN.
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
		terrain := roundpc.Terrain(t)
		// The worker's input must never alias the immutable cache key.
		terrain.Grafitti = bytes.Clone(t.Grafitti)
		land, err := generate(ctx, terrain)
		if err != nil || ctx.Err() != nil {
			return
		}
		img, err := roundpc.LandMask(land, roundpc.Terrain(t))
		if err != nil {
			return
		}
		if j.image = pregame.PreviewMask(img); j.image != "" {
			j.land = land
		}
	}()
}

func (m *mapPreview) snapshot(t pregame.Terrain) (string, string) {
	j := m.job
	if j == nil || !j.terrain.SamePreview(t) {
		return "", ""
	}
	select {
	case <-j.done:
		if j.image == "" {
			return "", "Keine Kartenvorschau verfügbar. Die Karte wird beim Start erneut erstellt."
		}
		return j.image, ""
	default:
		return "", "Kartenvorschau wird erstellt …"
	}
}

// Reuse only the exact landscape whose mask was checked. Preview failure must
// leave the normal start path available, including for other LAND layouts.
func (m *mapPreview) round(t pregame.Terrain) ([]byte, error) {
	if j := m.job; j != nil && j.terrain.SamePreview(t) {
		select {
		case <-m.ctx.Done():
			return nil, m.ctx.Err()
		case <-j.done:
			if j.land != nil && m.ctx.Err() == nil {
				return j.land, nil
			}
		}
	}
	m.clear()
	if err := m.ctx.Err(); err != nil {
		return nil, err
	}
	return m.generate(m.ctx, roundpc.Terrain(t))
}
