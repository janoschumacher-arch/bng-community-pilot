// Package runtimecfg persists the desktop client's non-secret game settings.
// Credentials deliberately have no representation in this package.
package runtimecfg

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Config contains only user-editable local paths. Both are validated again
// immediately before their respective use.
type Config struct {
	WrapperPath string `json:"wrapperPath"`
	GameFolder  string `json:"gameFolder"`
}

type file struct {
	Version int    `json:"version"`
	Wrapper string `json:"wrapperPath"`
	Folder  string `json:"gameFolder"`
}

// Load reads path. A missing file is an empty configuration; malformed or
// unknown data is never silently replaced.
func Load(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, errors.New("Die Desktop-Konfiguration konnte nicht gelesen werden.")
	}
	var stored file
	if err := json.Unmarshal(raw, &stored); err != nil || stored.Version != 1 {
		return Config{}, errors.New("Die Desktop-Konfiguration ist beschädigt und wird nicht überschrieben.")
	}
	return Config{WrapperPath: stored.Wrapper, GameFolder: stored.Folder}, nil
}

// Save atomically stores only the two non-secret paths.
func Save(path string, config Config) error {
	if strings.IndexByte(config.WrapperPath, 0) >= 0 || strings.IndexByte(config.GameFolder, 0) >= 0 {
		return errors.New("Ein konfigurierter Pfad enthält ein ungültiges NUL-Zeichen.")
	}
	raw, err := json.MarshalIndent(file{Version: 1, Wrapper: config.WrapperPath, Folder: config.GameFolder}, "", "  ")
	if err != nil {
		return errors.New("Die Desktop-Konfiguration konnte nicht erstellt werden.")
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return errors.New("Der gemeinsame Zustandsordner konnte nicht erstellt werden.")
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, raw, 0o600); err != nil {
		return errors.New("Die Desktop-Konfiguration konnte nicht gespeichert werden.")
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return errors.New("Die Desktop-Konfiguration konnte nicht ersetzt werden.")
	}
	return nil
}

// ValidateWrapper performs the same safety rules as the launcher without
// starting anything. It is called both when saving and when starting.
func ValidateWrapper(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("Bitte konfiguriere den Online-Wrapper (.cmd oder .exe).")
	}
	if !filepath.IsAbs(path) {
		return errors.New("Der Online-Wrapper muss ein absoluter Pfad sein.")
	}
	extension := strings.ToLower(filepath.Ext(path))
	if extension != ".cmd" && extension != ".exe" {
		return errors.New("Der Online-Wrapper muss eine .cmd- oder .exe-Datei sein.")
	}
	if strings.EqualFold(filepath.Base(path), "worms2.exe") {
		return errors.New("worms2.exe darf nicht direkt gestartet werden; wähle den Online-Wrapper.")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("Der konfigurierte Online-Wrapper wurde nicht als reguläre Datei gefunden.")
	}
	return nil
}

// ValidateFolderPath rejects ambiguous relative or malformed settings. The
// game-specific DATA/GAME.DAT check remains in watch.ValidateFolder.
func ValidateFolderPath(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("Bitte konfiguriere oder erkenne den Worms-2-Spielordner.")
	}
	if !filepath.IsAbs(path) {
		return errors.New("Der Spielordner muss ein absoluter Pfad sein.")
	}
	return nil
}
