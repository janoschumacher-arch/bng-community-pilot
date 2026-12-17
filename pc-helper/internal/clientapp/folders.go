package clientapp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"bngpilot/pc-helper/internal/dptransport"
	"bngpilot/pc-helper/internal/gamepath"
	"bngpilot/pc-helper/internal/roundpc"
	"bngpilot/pc-helper/internal/runtimecfg"
	"bngpilot/pc-helper/internal/watch"
)

// FolderSearch is a local desktop response, never part of a portal snapshot.
// It deliberately omits process identities, registry contents and raw errors.
type FolderSearch struct {
	Folders   []GameFolder `json:"folders"`
	Cancelled bool         `json:"cancelled,omitempty"`
	Error     string       `json:"error,omitempty"`
}

type GameFolder struct {
	Path   string `json:"path"`
	Source string `json:"source"`
	Status string `json:"status"`
}

var (
	errUnsafeFolder    = errors.New("Wähle einen lokalen Spielordner ohne Verknüpfung oder temporäres Rundenprofil.")
	errRoundFolder     = errors.New("Das ist ein temporäres Rundenprofil. Wähle den ursprünglichen Worms-2-Spielordner.")
	errChooseFolder    = errors.New("Wähle zuerst den Worms-2-Ordner unter Einstellungen.")
	errMultipleFolders = errors.New("Mehrere passende Installationen gefunden. Wähle den Spielordner unter Einstellungen.")
)

// Reject network and redirected paths before looking at any game files.
// The data directory and individual files can themselves be junctions or links.
func (c *Controller) checkInstallationPath(folder string) error {
	if err := runtimecfg.ValidateFolderPath(folder); err != nil {
		return err
	}
	rounds := filepath.Join(filepath.Dir(c.runtime.configPath), "rounds")
	if rel, err := filepath.Rel(rounds, folder); err == nil && filepath.IsLocal(rel) {
		return errRoundFolder
	}
	// Round copies can outlive their creator or belong to another profile.
	if strings.EqualFold(filepath.Base(filepath.Dir(folder)), "rounds") &&
		strings.HasPrefix(strings.ToLower(filepath.Base(folder)), "w2-") {
		return errRoundFolder
	}
	if !gamepath.IsLocal(folder) || !gamepath.IsLocal(filepath.Join(folder, "DATA", "GAME.DAT")) {
		return errUnsafeFolder
	}
	return nil
}

// CheckGameFiles and CheckInstallation are the same checks used for the
// private round. Neither executes anything from a discovered directory.
func compatibility(folder string) string {
	for _, name := range []string{"worms2.exe", "LANDGEN.EXE", filepath.Join("DATA", "SESSION.DAT"), "dpwsockx.dll", "Worm2NAT.ini", ".worms2-lan-sitzung"} {
		if !gamepath.IsLocal(filepath.Join(folder, name)) {
			return "nonlocal"
		}
	}
	if roundpc.CheckGameFiles(folder) != nil {
		return "version"
	}
	if info, err := os.Lstat(filepath.Join(folder, "Worm2NAT.ini")); err != nil || !info.Mode().IsRegular() {
		return "provider"
	}
	if err := dptransport.CheckInstallation(folder); err != nil {
		if dptransport.Unavailable(err) {
			return "unavailable"
		}
		return "provider"
	}
	return "ready"
}

func (c *Controller) inspectGameFolder(path, source string) GameFolder {
	path = strings.TrimSpace(path)
	if path != "" {
		path = filepath.Clean(path)
	}
	result := GameFolder{Path: path, Source: source}
	switch err := c.checkInstallationPath(path); err {
	case nil:
		if watch.ValidateFolder(path) != nil {
			result.Status = "missing"
		} else {
			result.Status = compatibility(path)
		}
	case errUnsafeFolder:
		result.Status = "nonlocal"
	case errRoundFolder:
		result.Status = "temporary"
	default:
		result.Status = "invalid"
	}
	return result
}

func (c *Controller) InspectGameFolder(path string) FolderSearch {
	return FolderSearch{Folders: []GameFolder{c.inspectGameFolder(path, "manual")}}
}

// Keep a stale saved choice visible so that a missing drive cannot silently
// switch the player to a different installation. Prefer saved, then running,
// then registry and conventional paths. This operation does not write settings.
func (c *Controller) findFolders(ctx context.Context, saved string, running []watch.Process, candidates []string) FolderSearch {
	result := FolderSearch{Folders: []GameFolder{}}
	seen := make(map[string]bool)
	var roots []os.FileInfo
	add := func(path, source string) {
		clean := filepath.Clean(strings.TrimSpace(path))
		key := strings.ToLower(clean)
		if seen[key] || ctx.Err() != nil {
			return
		}
		seen[key] = true
		item := c.inspectGameFolder(clean, source)
		if item.Status == "nonlocal" || item.Status == "temporary" || item.Status == "invalid" {
			if source == "saved" {
				result.Folders = append(result.Folders, item)
			}
			return
		}
		if source == "windows" && item.Status == "missing" {
			// Keep a real, incomplete installation in the list. Suppress
			// unrelated directories whose name merely resembles the game.
			if info, err := os.Lstat(filepath.Join(clean, "worms2.exe")); err != nil || !info.Mode().IsRegular() {
				return
			}
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			for _, old := range roots {
				if os.SameFile(info, old) {
					return
				}
			}
			roots = append(roots, info)
		}
		result.Folders = append(result.Folders, item)
	}
	if saved != "" {
		add(saved, "saved")
	}
	for _, p := range running {
		if p.PID > 0 && p.Started != "" && filepath.IsAbs(p.Path) && strings.EqualFold(filepath.Base(p.Path), "worms2.exe") {
			add(filepath.Dir(p.Path), "running")
		}
	}
	for _, path := range candidates {
		add(path, "windows")
	}
	if ctx.Err() != nil {
		return FolderSearch{Error: "unavailable"}
	}
	return result
}

func (c *Controller) FindGameFolders() FolderSearch {
	if !c.runtime.enabled {
		return FolderSearch{Error: "unavailable"}
	}
	c.mu.RLock()
	saved := c.config.GameFolder
	c.mu.RUnlock()
	// Failure to inspect a process must not make registry discovery unusable.
	processes, _ := c.runtime.processes.Running(c.ctx)
	return c.findFolders(c.ctx, saved, processes, gamepath.Candidates())
}

func (s FolderSearch) uniqueReady() (string, error) {
	if s.Error != "" {
		return "", errChooseFolder
	}
	chosen := ""
	for _, candidate := range s.Folders {
		if candidate.Status != "ready" {
			continue
		}
		if chosen != "" {
			return "", errMultipleFolders
		}
		chosen = candidate.Path
	}
	if chosen == "" {
		return "", errChooseFolder
	}
	return chosen, nil
}

// NetworkGameFolder runs after CheckNetworkStart has established that the
// game is closed. Do not ask a running process for the path here. An
// unambiguous compatible discovery is for this round only. Only an explicit
// settings change persists the choice.
func (c *Controller) NetworkGameFolder(ctx context.Context) (string, error) {
	c.mu.RLock()
	saved := c.config.GameFolder
	c.mu.RUnlock()
	if saved != "" {
		if err := c.checkInstallationPath(saved); err != nil {
			return "", err
		}
		if watch.ValidateFolder(saved) != nil {
			return "", errChooseFolder
		}
		return saved, nil
	}
	return c.findFolders(ctx, "", nil, gamepath.Candidates()).uniqueReady()
}
