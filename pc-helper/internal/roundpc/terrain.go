package roundpc

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

var assetComponent = regexp.MustCompile("^[A-Za-z0-9_'-]{1,32}$")
var maskHeader = []byte{73, 77, 71, 26, 143, 140, 2, 0, 0, 1, 0, 128, 7, 184, 2}

type Terrain struct {
	Theme, Water             string
	Seed, Variation, A, B, C int
	Grafitti                 []byte
}

func validLand(b []byte) bool {
	return len(b) >= 167055 && len(b) <= 16<<20 && bytes.Equal(b[:4], []byte{'L', 'N', 'D', 26}) &&
		int(binary.LittleEndian.Uint32(b[4:8])) == len(b)
}

func (t Terrain) args() ([]string, error) {
	if !assetComponent.MatchString(t.Theme) || !assetComponent.MatchString(t.Water) {
		return nil, errors.New("Unbekanntes Landschafts- oder Wasserthema.")
	}
	level, water := ".\\data\\level\\"+t.Theme, ".\\data\\water\\"+t.Water
	signed := func(n int) string { return strconv.FormatInt(int64(int32(n)), 10) }
	unsigned := func(n int) string { return strconv.FormatUint(uint64(uint32(n)), 10) }
	if len(t.Grafitti) > 0 {
		if len(t.Grafitti) != 167055 || !bytes.HasPrefix(t.Grafitti, maskHeader) {
			return nil, errors.New("Ungültige Kartenmaske.")
		}
		return []string{"/grafitti", "ROUND.LND", "ROUND.IMG", level, water, "0", signed(t.Variation), unsigned(t.C)}, nil
	}
	return []string{"/generate", "ROUND.LND", level, water, signed(t.Seed), unsigned(t.Variation), unsigned(t.C), unsigned(t.B), unsigned(t.A)}, nil
}

// Generate uses the verified local generator, relative media names and an
// isolated current directory. The executable never receives peer-supplied paths.
func (p *Profile) Generate(ctx context.Context, t Terrain) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started || p.closed {
		return nil, errors.New("Vorbereitung beendet.")
	}
	args, err := t.args()
	if err != nil {
		return nil, err
	}
	for _, path := range []string{filepath.Join(p.dir, "DATA", "LEVEL", t.Theme), filepath.Join(p.dir, "DATA", "WATER", t.Water)} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() {
			return nil, errors.New("Für die Karte fehlen lokale Landschafts- oder Wasserdaten.")
		}
	}
	exe := filepath.Join(p.dir, "LANDGEN.EXE")
	if err := checkFile(exe, generatorHash); err != nil {
		return nil, err
	}
	land, image := filepath.Join(p.dir, "ROUND.LND"), filepath.Join(p.dir, "ROUND.IMG")
	for _, file := range []string{land, image} {
		if _, err := os.Lstat(file); !os.IsNotExist(err) {
			return nil, errors.New("Die vorherige Kartenerstellung ist noch nicht abgeschlossen.")
		}
	}
	if len(t.Grafitti) > 0 {
		if err := os.WriteFile(image, t.Grafitti, 0600); err != nil {
			return nil, err
		}
		defer os.Remove(image)
	}
	defer os.Remove(land)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = p.dir
	hideGenerator(cmd)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("Der lokale Kartengenerator ist fehlgeschlagen.")
	}
	info, err := os.Lstat(land)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return nil, errors.New("Der Kartengenerator hat keine gültige Datei erzeugt.")
	}
	b, err := os.ReadFile(land)
	if err != nil || !validLand(b) {
		return nil, errors.New("Unvollständige Landschaftsdatei.")
	}
	return b, nil
}
