package diagnostics

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/gamepath"
)

type manifest struct {
	Schema           int    `json:"schema"`
	Version          string `json:"version"`
	Build            string `json:"build"`
	WindowsBuild     string `json:"windowsBuild,omitempty"`
	WebView          string `json:"webView2Installed,omitempty"`
	ExecutableSHA256 string `json:"executableSHA256"`
}

var (
	versionPattern = regexp.MustCompile(`^[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,5}$`)
	buildPattern   = regexp.MustCompile(`^P[0-9]{1,5}$`)
	windowsPattern = regexp.MustCompile(`^[0-9]{4,6}$`)
	webviewPattern = regexp.MustCompile(`^[0-9]{2,4}\.0\.[0-9]{3,5}\.[0-9]{1,5}$`)
)

// Package is a frozen, one-use view, so concurrent play cannot add records
// between the user's inspection and the native save dialog.
type Package struct {
	Preview string
	data    []byte
	expires time.Time
}

func (r *Recorder) Prepare(version, build string) *Package {
	if !versionPattern.MatchString(version) || !buildPattern.MatchString(build) {
		return nil
	}
	text, ok := r.Snapshot()
	if !ok {
		return nil
	}
	hash, ok := imageHash()
	if !ok {
		return nil
	}
	windows, webview := versions()
	if !windowsPattern.MatchString(windows) {
		windows = ""
	}
	if !webviewPattern.MatchString(webview) {
		webview = ""
	}
	meta, err := json.MarshalIndent(manifest{1, version, build, windows, webview, hash}, "", "  ")
	if err != nil {
		return nil
	}
	meta = append(meta, '\n')
	sums := fmt.Sprintf("%x  manifest.json\n%x  events.jsonl\n", sha256.Sum256(meta), sha256.Sum256([]byte(text)))
	var archive bytes.Buffer
	var preview strings.Builder
	writer := zip.NewWriter(&archive)
	for _, file := range []struct{ name, body string }{
		{"manifest.json", string(meta)},
		{"events.jsonl", text},
		{"SHA256SUMS.txt", sums},
	} {
		fmt.Fprintf(&preview, "--- %s ---\n%s\n", file.name, file.body)
		out, err := writer.Create(file.name)
		if err != nil {
			return nil
		}
		if _, err = io.WriteString(out, file.body); err != nil {
			return nil
		}
	}
	if writer.Close() != nil {
		return nil
	}
	return &Package{preview.String(), archive.Bytes(), time.Now().Add(10 * time.Minute)}
}

func imageHash() (string, bool) {
	name, err := os.Executable()
	if err != nil || !gamepath.IsLocal(name) {
		return "", false
	}
	f, err := os.Open(name)
	if err != nil {
		return "", false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 256<<20 {
		return "", false
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, info.Size()+1))
	if err != nil || n != info.Size() {
		return "", false
	}
	return fmt.Sprintf("%x", h.Sum(nil)), true
}

func (p *Package) Valid() bool {
	return p != nil && len(p.data) > 0 && time.Now().Before(p.expires)
}

// The path comes only from the native picker. Refuse existing files,
// redirected destinations and anything inside the live profile.
func (p *Package) Save(path, profile string) bool {
	if !p.Valid() || !gamepath.IsLocal(path) || !filepath.IsAbs(profile) || !strings.EqualFold(filepath.Ext(path), ".zip") {
		return false
	}
	if rel, err := filepath.Rel(profile, path); err == nil && filepath.IsLocal(rel) {
		return false
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return false
	}
	_, writeErr := f.Write(p.data)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		removeFile(path)
		return false
	}
	p.data = nil
	return true
}
