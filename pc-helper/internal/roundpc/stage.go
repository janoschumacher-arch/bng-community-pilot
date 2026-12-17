// Package roundpc stages a negotiated round in a private copy of a local
// Windows installation. Neither the installation nor a previous game's
// result files are ever used as output.
package roundpc

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"bngpilot/pc-helper/internal/dptransport"
	"bngpilot/pc-helper/internal/w2file"
)

// These are the builds verified by the two-player PC fixtures. Admitting
// another build requires checking its handoff and configuration formats.
const (
	engineHash    = "b7233f631a668fb5317f05b0856059f44b6724ce3efda9c33f96e7c9cb5d743d"
	generatorHash = "bda1c89f8144e1f8c2d978ea0de4a71dd44d844f375fda12a2aa61b4398f303f"
	sessionHash   = "f412df536cc0d8d3f6856cec182f14da32b3a17ddb1201054ad7fb270b57637c"
)

type Profile struct {
	dir                      string
	parent                   string
	mu                       sync.Mutex
	started, running, closed bool
}

func (p *Profile) Dir() string { return p.dir }

func checkFile(path, expected string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return fmt.Errorf("Spieldatei %s fehlt oder ist ungültig", filepath.Base(path))
	}
	data, err := os.ReadFile(path)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != expected {
		return fmt.Errorf("nicht unterstützte Version von %s", filepath.Base(path))
	}
	return nil
}

// CheckGameFiles validates the engine, map generator and session format independently of the network provider.
func CheckGameFiles(folder string) error {
	if !filepath.IsAbs(folder) {
		return errors.New("Bitte die lokale Worms-2-Installation auswählen.")
	}
	for _, pair := range [][2]string{{"worms2.exe", engineHash}, {"LANDGEN.EXE", generatorHash}, {filepath.Join("DATA", "SESSION.DAT"), sessionHash}} {
		if err := checkFile(filepath.Join(folder, pair[0]), pair[1]); err != nil {
			return err
		}
	}
	return nil
}

func Check(folder string) error {
	if err := CheckGameFiles(folder); err != nil {
		return err
	}
	return checkNetworkFiles(folder)
}

func checkNetworkFiles(folder string) error {
	if err := dptransport.CheckProvider(folder); err != nil {
		return err
	}
	if f, err := os.Lstat(filepath.Join(folder, "Worm2NAT.ini")); err != nil || !f.Mode().IsRegular() {
		return errors.New("Worm2NAT.ini fehlt. Prüfe die Online-Installation.")
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	return errors.Join(copyErr, out.Close())
}

// Copy only engine data and locally installed runtime components. In
// particular do not copy logs, saved matches, the address book or chat data.
func copyRuntime(ctx context.Context, source, target string) error {
	return filepath.WalkDir(source, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if path == source {
			return nil
		}
		rel, err := filepath.Rel(source, path)
		if err != nil || !filepath.IsLocal(rel) {
			return errors.New("Ungültiger Spielpfad.")
		}
		key := strings.ToLower(filepath.ToSlash(rel))
		if d.Type()&os.ModeSymlink != 0 {
			return errors.New("Verknüpfungen im Spielordner können nicht übernommen werden.")
		}
		if d.IsDir() {
			switch strings.SplitN(key, "/", 2)[0] {
			case "data", "music", "levels", "options", "teams", "weapons", "binaries":
				return os.Mkdir(filepath.Join(target, rel), 0700)
			default:
				return fs.SkipDir
			}
		}
		if !d.Type().IsRegular() {
			return nil
		}
		switch filepath.Ext(key) {
		case ".log", ".bak", ".tmp":
			return nil
		}
		switch key {
		case "data/stats.dat", "data/stats.txt", "data/land.dat", "data/game.dat", "teams/internet.dat", "worm2nat.ini", "fkdrp.dll", "fkupdate.dll":
			return nil
		}
		if !strings.Contains(key, "/") && key != "worms2.exe" && key != "landgen.exe" && key != "language.txt" && !strings.HasSuffix(key, ".ini") && !strings.HasSuffix(key, ".dll") {
			return nil
		}
		return copyFile(path, filepath.Join(target, rel))
	})
}

func relayConfig(server, nick string) ([]byte, error) {
	host := map[string]string{"FRAG_NET": "master.frag-net.com", "NETWORKS_333": "worms2.333networks.com", "LOOPBACK": "127.0.0.1"}[server]
	if host == "" || strings.TrimSpace(nick) != nick || len(nick) == 0 {
		return nil, errors.New("Ungültiger Server oder Spielername.")
	}
	encoded, err := western(nick)
	if err != nil || len(encoded) > 16 {
		return nil, errors.New("Der Spielername muss für die Runde in 16 westeuropäische Zeichen passen.")
	}
	return []byte("[Settings]\r\nEnabled=1\r\nEnableConsole=0\r\nLogToFile=0\r\nLastServerIP=" + host + "\r\nUsername=" + encoded + "\r\n"), nil
}

// Windows-1252 is the protocol encoding used by the legacy game.
func western(s string) (string, error) {
	const extras = "€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ"
	var out []byte
	for _, r := range s {
		switch {
		case r >= 32 && r < 127 || r >= 160 && r <= 255:
			out = append(out, byte(r))
		case r > 255 && strings.ContainsRune(extras, r):
			out = append(out, byte(128+len([]rune(extras[:strings.IndexRune(extras, r)]))))
		default:
			return "", errors.New("Zeichen außerhalb des unterstützten Zeichensatzes.")
		}
	}
	return string(out), nil
}

func Prepare(ctx context.Context, folder, parent, server, nick string) (*Profile, error) {
	config, err := relayConfig(server, nick)
	if err != nil {
		return nil, err
	}
	if err = Check(folder); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(parent) {
		return nil, errors.New("Ungültiger Arbeitsordner.")
	}
	if err = os.MkdirAll(parent, 0700); err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return nil, err
	}
	source, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return nil, err
	}
	if rel, e := filepath.Rel(source, root); e == nil && filepath.IsLocal(rel) {
		return nil, errors.New("Das Rundenprofil darf nicht im Originalspiel liegen.")
	}
	dir, err := os.MkdirTemp(root, "w2-")
	if err != nil {
		return nil, err
	}
	p := &Profile{dir: dir, parent: root}
	ok := false
	defer func() {
		if !ok {
			_ = p.Close()
		}
	}()
	if err = copyRuntime(ctx, source, dir); err != nil {
		return nil, fmt.Errorf("Privates Spielprofil konnte nicht erstellt werden: %w", err)
	}
	if err = os.WriteFile(filepath.Join(dir, "Worm2NAT.ini"), config, 0600); err != nil {
		return nil, err
	}
	// The observer requires the file to exist when it takes the baseline.
	// A placeholder cannot be mistaken for a valid GAME.DAT.
	if err = os.WriteFile(filepath.Join(dir, "DATA", "GAME.DAT"), nil, 0600); err != nil {
		return nil, err
	}
	if err = Check(dir); err != nil {
		return nil, err
	}
	ok = true
	return p, nil
}

// Close only removes the private directory created by this instance. Never
// discard its contents while the original game is still running.
func (p *Profile) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	if p.running {
		return errors.New("Die Spielrunde läuft noch.")
	}
	if p.dir == "" || p.parent == "" || filepath.Dir(p.dir) != p.parent || !strings.HasPrefix(filepath.Base(p.dir), "w2-") {
		return errors.New("Unerwartetes Arbeitsverzeichnis.")
	}
	actual, err := filepath.EvalSymlinks(p.dir)
	if err != nil || !strings.EqualFold(actual, p.dir) {
		return errors.New("Rundenordner nicht mehr eindeutig.")
	}
	if err = os.RemoveAll(p.dir); err != nil {
		return err
	}
	p.closed = true
	return nil
}

type Process struct {
	PID     int
	Created time.Time
	Done    <-chan error
	Exit    <-chan bool // Separate confirmation for the integrated result watcher.
}

// Launch is the only transition from a negotiated setup to the original game.
// The caller must have armed the report watcher before making this call.
func (p *Profile) Launch(game, land []byte) (Process, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started || p.closed {
		return Process{}, errors.New("Die Runde wurde bereits gestartet oder verlassen.")
	}
	if !w2file.IsGameFile(game) || !validLand(land) {
		return Process{}, errors.New("Die ausgehandelten Rundendaten sind unvollständig.")
	}
	if err := Check(p.dir); err != nil {
		return Process{}, err
	}
	if err := os.WriteFile(filepath.Join(p.dir, "DATA", "LAND.DAT"), land, 0600); err != nil {
		return Process{}, err
	}
	if err := os.WriteFile(filepath.Join(p.dir, "DATA", "GAME.DAT"), game, 0600); err != nil {
		return Process{}, err
	}
	cmd := exec.Command(filepath.Join(p.dir, "worms2.exe"))
	cmd.Dir = p.dir
	if err := cmd.Start(); err != nil {
		return Process{}, errors.New("Das Originalspiel konnte nicht gestartet werden.")
	}
	p.started, p.running = true, true
	created := creationTime(cmd.Process.Pid)
	done := make(chan error, 1)
	exit := make(chan bool, 1)
	go func() {
		err := cmd.Wait()
		exit <- err == nil
		p.mu.Lock()
		p.running = false
		p.mu.Unlock()
		done <- err
		close(done)
	}()
	return Process{PID: cmd.Process.Pid, Created: created, Done: done, Exit: exit}, nil
}
