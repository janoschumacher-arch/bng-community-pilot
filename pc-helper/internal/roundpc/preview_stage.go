package roundpc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var (
	errPreviewPath    = errors.New("Die Vorschau benötigt getrennte lokale Ordner ohne Verknüpfungen.")
	errPreviewInput   = errors.New("Die Dateien für die Kartenvorschau fehlen, sind ungültig oder wurden geändert.")
	errPreviewStage   = errors.New("Der private Vorschauordner konnte nicht vorbereitet werden.")
	errPreviewCleanup = errors.New("Der private Vorschauordner konnte nicht vollständig entfernt werden.")
)

// PreviewDirectory checks each component of an existing local preview path
// from the volume down, before opening a directory through a junction.
// UNC and device paths must fail before the first filesystem call.
func PreviewDirectory(dir string) bool {
	dir = filepath.FromSlash(dir)
	if !filepath.IsAbs(dir) || dir != filepath.Clean(dir) {
		return false
	}
	volume := filepath.VolumeName(dir)
	if runtime.GOOS == "windows" && (len(volume) != 2 || volume[1] != ':') {
		return false
	}
	base := volume + string(os.PathSeparator)
	for _, part := range strings.Split(strings.TrimPrefix(dir, base), string(os.PathSeparator)) {
		if !filepath.IsLocal(part) {
			return false
		}
		base = filepath.Join(base, part)
		info, err := os.Lstat(base)
		if err != nil || !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return false
		}
	}
	real, err := filepath.EvalSymlinks(dir)
	return err == nil && strings.EqualFold(real, dir)
}

func previewRoots(source, root string) bool {
	if !PreviewDirectory(source) || !PreviewDirectory(root) {
		return false
	}
	if !strings.EqualFold(filepath.VolumeName(source), filepath.VolumeName(root)) {
		return true
	}
	a, errA := filepath.Rel(source, root)
	b, errB := filepath.Rel(root, source)
	return errA == nil && errB == nil && !filepath.IsLocal(a) && !filepath.IsLocal(b)
}

type previewAsset struct {
	name   string
	limit  int64
	digest [sha256.Size]byte
}

// The installed themes use one archive and one small text file each. Do
// not enumerate or copy sibling assets, runtime DLLs, voices or game state.
func previewInputs(t Terrain) ([]previewAsset, error) {
	if _, err := t.args(); err != nil || !filepath.IsLocal(t.Theme) || !filepath.IsLocal(t.Water) {
		return nil, errPreviewInput
	}
	level := filepath.Join("DATA", "LEVEL", t.Theme)
	water := filepath.Join("DATA", "WATER", t.Water)
	return []previewAsset{
		{name: "LANDGEN.EXE", limit: 4 << 20},
		{name: filepath.Join(level, "LEVEL.DIR"), limit: 4 << 20},
		{name: filepath.Join(level, "FRICTION.TXT"), limit: 64},
		{name: filepath.Join(water, "WATER.DIR"), limit: 4 << 20},
		{name: filepath.Join(water, "COLOUR.TXT"), limit: 4096},
	}, nil
}

func (a previewAsset) read(ctx context.Context, dir string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, a.name)
	if !PreviewDirectory(filepath.Dir(path)) {
		return nil, errPreviewPath
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > a.limit {
		return nil, errPreviewInput
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errPreviewInput
	}
	defer file.Close()
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		return nil, errPreviewInput
	}
	data, err := io.ReadAll(io.LimitReader(file, a.limit+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, errPreviewInput
	}
	return data, ctx.Err()
}

func copyPreviewAssets(ctx context.Context, source, stage string, files []previewAsset) error {
	if !PreviewDirectory(stage) {
		return errPreviewStage
	}
	for i := range files {
		a := &files[i]
		raw, err := a.read(ctx, source)
		if err != nil {
			return err
		}
		a.digest = sha256.Sum256(raw)
		if a.name == "LANDGEN.EXE" && hex.EncodeToString(a.digest[:]) != generatorHash {
			return errPreviewInput
		}
		// Create one component at a time. Do not let a pre-existing link
		// redirect even an intermediate directory creation outside this job.
		dir := stage
		if parent := filepath.Dir(a.name); parent != "." {
			for _, part := range strings.Split(parent, string(os.PathSeparator)) {
				dir = filepath.Join(dir, part)
				if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
					return errPreviewStage
				}
				if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
					return errPreviewStage
				}
			}
		}
		dest := filepath.Join(stage, a.name)
		f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return errPreviewStage
		}
		_, err = f.Write(raw)
		if f.Close() != nil || err != nil {
			return errPreviewStage
		}
	}
	return ctx.Err()
}

func verifyPreviewAssets(ctx context.Context, source, stage string, files []previewAsset) error {
	for _, a := range files {
		for _, dir := range []string{source, stage} {
			raw, err := a.read(ctx, dir)
			if err != nil {
				return err
			}
			if sha256.Sum256(raw) != a.digest {
				return errPreviewInput
			}
		}
	}
	return ctx.Err()
}

// GeneratePreview runs only the pinned local generator in a fresh workspace.
// No session, lobby, player state or game process is prepared. The caller
// must pair the returned LND with this exact terrain when calling LandMask.
func GeneratePreview(ctx context.Context, source, root string, t Terrain) (land []byte, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" {
		return nil, errors.New("Die erzeugte Kartenvorschau ist nur unter Windows verfügbar.")
	}
	files, err := previewInputs(t)
	if err != nil {
		return nil, err
	}
	source, root = filepath.FromSlash(source), filepath.FromSlash(root)
	if !previewRoots(source, root) {
		return nil, errPreviewPath
	}
	t.Grafitti = bytes.Clone(t.Grafitti)
	dir, err := os.MkdirTemp(root, "w2-preview-")
	if err != nil {
		return nil, errPreviewStage
	}
	p := &Profile{dir: dir, parent: root}
	defer func() {
		if p.Close() != nil {
			err = errors.Join(err, errPreviewCleanup)
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			land = nil
		}
	}()
	if err := copyPreviewAssets(ctx, source, dir, files); err != nil {
		return nil, err
	}
	land, err = p.Generate(ctx, t)
	if err != nil {
		return nil, err
	}
	if err := verifyPreviewAssets(ctx, source, dir, files); err != nil {
		return nil, err
	}
	return land, nil
}
