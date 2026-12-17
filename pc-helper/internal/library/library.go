// Package library manages a per-installation overlay. The selected original
// installation is read-only. Only roundpc's fresh private copy is overlaid.
package library

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"bngpilot/pc-helper/internal/pregame"
)

type View struct {
	Teams         []Team   `json:"teams"`
	Voices        []string `json:"voices"`
	Levels        []Entry  `json:"levels"`
	Themes        []string `json:"themes"`
	Waters        []string `json:"waters"`
	Revision      string   `json:"revision"`
	MapRevision   string   `json:"mapRevision"`
	Backup        bool     `json:"backup"`
	BackupCount   int      `json:"backupCount"`
	TeamProblem   string   `json:"teamProblem,omitempty"`
	BackupProblem string   `json:"backupProblem,omitempty"`
	CanReset      bool     `json:"canReset"`
	Local         bool     `json:"local"`
	Message       string   `json:"message"`
	Error         string   `json:"error"`
}

type Entry struct {
	Name          string `json:"name"`
	Local         bool   `json:"local"`
	Archived      bool   `json:"archived,omitempty"`
	Revision      string `json:"revision,omitempty"`
	Problem       string `json:"problem,omitempty"`
	Conflict      bool   `json:"conflict,omitempty"`
	Backup        bool   `json:"backup,omitempty"`
	BackupProblem string `json:"backupProblem,omitempty"`
	activeHash    string
	backupHash    string
}

type Store struct {
	StateDir   string
	GameFolder string
}

type profile struct {
	root, game string
	teams      teamFiles
	view       View
}

const (
	maxTeams   = 65536
	teamFile   = "W2TEAM.ST1"
	backupFile = "Teams.backup"
	maxMaps    = 128
)

var (
	mu          sync.Mutex
	errInstall  = errors.New("Wähle zuerst die Worms-2-Installation in den Einstellungen aus.")
	errProfile  = errors.New("Der private Bibliotheksordner ist nicht verfügbar.")
	errRead     = errors.New("Die Datei fehlt, ist zu groß oder kann nicht gelesen werden.")
	errWrite    = errors.New("Die private Kopie konnte nicht gespeichert werden.")
	errStage    = errors.New("Die Bibliothek lässt sich nur auf ein privates Rundenprofil anwenden.")
	errConflict = errors.New("Diese Auswahl ist veraltet. Lade die Bibliothek neu.")
	levelName   = regexp.MustCompile("(?i)^[a-z0-9][a-z0-9 _.-]{0,40}$")
	mediaName   = regexp.MustCompile("^[a-zA-Z0-9_'-]{1,24}$")
)

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

// Equal data in another installation must never authorize an old editor.
func (p *profile) revision(parts ...string) string {
	return digest([]byte(p.root + "\x00" + strings.Join(parts, "\x00")))
}

func directory(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errProfile
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", errProfile
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return "", errProfile
	}
	return real, nil
}

func inside(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && filepath.IsLocal(rel)
}

func ensureSubdir(base, name string) (string, error) {
	dir := filepath.Join(base, name)
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return "", errProfile
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errProfile
	}
	actual, err := filepath.EvalSymlinks(dir)
	if err != nil || !strings.EqualFold(actual, dir) {
		return "", errProfile
	}
	return dir, nil
}

func (s Store) open() (*profile, error) {
	game, err := directory(s.GameFolder)
	if err != nil {
		return nil, errInstall
	}
	if info, err := os.Stat(filepath.Join(game, "worms2.exe")); err != nil || !info.Mode().IsRegular() {
		return nil, errInstall
	}
	state, err := directory(s.StateDir)
	if err != nil || inside(game, state) {
		return nil, errProfile
	}
	base, err := ensureSubdir(state, "library")
	if err != nil {
		return nil, err
	}
	root, err := ensureSubdir(base, digest([]byte(strings.ToLower(game))))
	if err != nil {
		return nil, err
	}
	return &profile{root: root, game: game}, nil
}

func bounded(path string, limit int) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, errRead
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errRead
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(b) > limit {
		return nil, errRead
	}
	return b, nil
}

// Write and close a private file before publishing its contents.
func stageBytes(dir, pattern string, b []byte) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", errWrite
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		os.Remove(f.Name())
		return "", errWrite
	}
	return f.Name(), nil
}

func atomicWrite(path string, b []byte) error {
	tmp, err := stageBytes(filepath.Dir(path), ".library-*", b)
	if err != nil {
		return err
	}
	if os.Rename(tmp, path) != nil {
		os.Remove(tmp)
		return errWrite
	}
	return nil
}

// A short write must never leave a partial archive at the final name.
// Publish without replacing a concurrent writer's file, even on Windows.
func keepDamagedBytes(path string, raw []byte, limit int) error {
	if len(raw) > limit {
		return errWrite
	}
	same := func() bool {
		saved, err := bounded(path, limit)
		return err == nil && bytes.Equal(saved, raw)
	}
	if same() {
		return nil
	}
	tmp, err := stageBytes(filepath.Dir(path), ".library-*", raw)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if publishExclusive(tmp, path) != nil && !same() {
		return errWrite
	}
	return nil
}

func directories(folder string, media bool) []string {
	list := []string{}
	entries, _ := os.ReadDir(folder)
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || !filepath.IsLocal(name) {
			continue
		}
		if media {
			if !mediaName.MatchString(name) {
				continue
			}
			name = strings.ToUpper(name)
		} else if _, err := pregame.EncodeLabel(name, 35); err != nil {
			continue
		}
		list = append(list, name)
	}
	slices.Sort(list)
	return list
}

func (p *profile) load() error {
	p.view = View{}
	p.loadTeams()
	p.view.Voices = directories(filepath.Join(p.game, "DATA", "WAV", "Speech"), false)
	p.view.Themes = directories(filepath.Join(p.game, "DATA", "LEVEL"), true)
	p.view.Themes = slices.DeleteFunc(p.view.Themes, func(theme string) bool {
		return !pregame.SupportsTheme(p.game, theme)
	})
	p.view.Waters = directories(filepath.Join(p.game, "DATA", "WATER"), true)
	return p.loadMaps()
}

func (s Store) update(f func(*profile) (string, error)) View {
	mu.Lock()
	defer mu.Unlock()
	p, err := s.open()
	if err != nil {
		return View{Error: err.Error()}
	}
	if err := p.load(); err != nil {
		return View{Error: err.Error()}
	}
	if f != nil {
		note, err := f(p)
		if err != nil {
			p.view.Error = err.Error()
			return p.view
		}
		if err := p.load(); err != nil {
			return View{Error: err.Error()}
		}
		p.view.Message = note
	}
	return p.view
}

func (s Store) Read() View { return s.update(nil) }

// Apply runs after roundpc.Prepare and before pregame.New. Reject links and
// original directories, even when source and destination are aliases.
func Apply(stateDir, gameFolder, stagedDir string) error {
	mu.Lock()
	defer mu.Unlock()
	p, err := (Store{stateDir, gameFolder}).open()
	if err != nil {
		return err
	}
	stage, err := directory(stagedDir)
	if err != nil || !strings.EqualFold(filepath.Clean(stagedDir), stage) ||
		!strings.HasPrefix(filepath.Base(stage), "w2-") || inside(p.game, stage) || inside(stage, p.game) || inside(p.root, stage) {
		return errStage
	}
	// A stage is only writable before the dynamic GAME.DAT is committed.
	marker, err := os.Lstat(filepath.Join(stage, "DATA", "GAME.DAT"))
	if err != nil || !marker.Mode().IsRegular() || marker.Size() != 0 {
		return errStage
	}
	if err := p.load(); err != nil {
		return err
	}
	if p.view.TeamProblem != "" {
		return errors.New(p.view.TeamProblem + " Prüfe die Teamliste unter Teams & Karten.")
	}
	if p.view.Local {
		out, err := ensureSubdir(stage, "TEAMS")
		if err != nil {
			return errStage
		}
		if err := atomicWrite(filepath.Join(out, teamFile), p.teams.local.raw); err != nil {
			return err
		}
	}
	count := 0
	for _, m := range p.view.Levels {
		if !m.Local || m.Archived {
			continue
		}
		if m.Conflict {
			return errors.New("Eigene Karte „" + m.Name + "“ und Installation verwenden denselben Namen. Löse den Konflikt unter Teams & Karten.")
		}
		if m.Problem != "" {
			// Keep the faulty file available for manual recovery. Never
			// replace it with a backup or an installed map of the same name.
			continue
		}
		count++
		if count > maxMaps {
			return errProfile
		}
		target, err := ensureSubdir(stage, "LEVELS")
		if err != nil {
			return errStage
		}
		dest := filepath.Join(target, m.Name+".lev")
		if _, err := os.Lstat(dest); !os.IsNotExist(err) {
			return errDuplicateMap
		}
		data, err := bounded(filepath.Join(p.root, m.Name+".lev"), 1<<20)
		if err != nil || digest(data) != m.activeHash {
			return errConflict
		}
		if err := atomicWrite(dest, data); err != nil {
			return err
		}
	}
	return nil
}
