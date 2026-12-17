package clientapp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bngpilot/pc-helper/internal/runtimecfg"
	"bngpilot/pc-helper/internal/watch"
)

type folderStore struct{ SessionStore }

func newFolderController(t *testing.T, root string) *Controller {
	t.Helper()
	c, err := New(context.Background(), Options{Portal: "http://127.0.0.1:1", Store: folderStore{}, Runtime: RuntimeOptions{StateDir: root}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func folderFixture(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "DATA"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "DATA", "GAME.DAT"), []byte("data only"), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestFolderSearchIsReadOnly(t *testing.T) {
	root := t.TempDir()
	c := newFolderController(t, root)
	saved := filepath.Join(root, "absent")
	live := folderFixture(t, filepath.Join(root, "Live"))
	other := folderFixture(t, filepath.Join(root, "Other"))
	transient := folderFixture(t, filepath.Join(root, "rounds", "w2-123"))
	elsewhere := folderFixture(t, filepath.Join(root, "alternate", "rounds", "w2-456"))
	procs := []watch.Process{
		{PID: 1, Started: "a", Path: filepath.Join(live, "worms2.exe")},
		{PID: 2, Started: "b", Path: filepath.Join(transient, "worms2.exe")},
		{PID: 3, Started: "c", Path: filepath.Join(elsewhere, "worms2.exe")},
		{PID: 4, Path: filepath.Join(root, "no-start", "worms2.exe")},
	}
	result := c.findFolders(context.Background(), saved, procs, []string{live, strings.ToUpper(live), other, transient, elsewhere, "relative", root})
	if len(result.Folders) != 3 || result.Folders[0] != (GameFolder{saved, "saved", "missing"}) ||
		result.Folders[1] != (GameFolder{live, "running", "version"}) || result.Folders[2] != (GameFolder{other, "windows", "version"}) {
		t.Fatalf("unexpected candidates %+v", result)
	}
	for path, status := range map[string]string{live: "version", saved: "missing", transient: "temporary", elsewhere: "temporary", "relative": "invalid", "": "invalid"} {
		got := c.InspectGameFolder(path)
		if len(got.Folders) != 1 || got.Folders[0].Status != status || got.Folders[0].Source != "manual" {
			t.Fatalf("want %s, got %+v", status, got)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "desktop.json")); !os.IsNotExist(err) {
		t.Fatal("inspection persisted configuration")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.findFolders(ctx, saved, nil, []string{live}).uniqueReady(); err == nil {
		t.Fatal("cancelled search returned a path")
	}
}

func TestFolderChoiceRequiresOneCompatibleGame(t *testing.T) {
	result := FolderSearch{Folders: []GameFolder{{"data", "windows", "version"}, {"unpatched", "running", "provider"}}}
	if _, err := result.uniqueReady(); !errors.Is(err, errChooseFolder) {
		t.Fatal("accepted incomplete installation")
	}
	result.Folders = append(result.Folders, GameFolder{"first", "windows", "ready"})
	if got, err := result.uniqueReady(); got != "first" || err != nil {
		t.Fatal("unique compatible installation missed")
	}
	result.Folders = append(result.Folders, GameFolder{"second", "running", "ready"})
	if _, err := result.uniqueReady(); !errors.Is(err, errMultipleFolders) {
		t.Fatal("ambiguous installation selected")
	}
}

func TestFolderIndependentOfOptionalLauncher(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "desktop.json")
	stale := filepath.Join(root, "removed.cmd")
	gone := filepath.Join(root, "missing")
	if err := runtimecfg.Save(cfg, runtimecfg.Config{WrapperPath: stale, GameFolder: gone}); err != nil {
		t.Fatal(err)
	}
	c := newFolderController(t, root)
	if _, err := c.NetworkGameFolder(context.Background()); !errors.Is(err, errChooseFolder) {
		t.Fatal("missing selection silently replaced")
	}
	dir := folderFixture(t, filepath.Join(root, "game"))
	if got := c.SetRuntimeConfig(stale, dir); got.Error != "" || got.Config.WrapperPath != stale || got.Config.GameFolder != dir {
		t.Fatal(got.Error)
	}
	if got := c.StartGame(); got.Error == "" {
		t.Fatal("stale launcher accepted")
	}
	if got := c.SetRuntimeConfig(filepath.Join(root, "new-missing.cmd"), dir); got.Error == "" {
		t.Fatal("unverified new launcher accepted")
	}
	if got := c.SetRuntimeConfig("", dir); got.Error != "" {
		t.Fatal(got.Error)
	}
	stored, err := runtimecfg.Load(cfg)
	if err != nil || stored.WrapperPath != "" || stored.GameFolder != dir {
		t.Fatal("optional launcher required")
	}
	if got, err := c.NetworkGameFolder(context.Background()); err != nil || got != dir {
		t.Fatal("explicit selection lost")
	}
}
