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
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestBoundedRetention(t *testing.T) {
	dir := t.TempDir()
	j := journal{dir: dir}
	now := time.Now().Truncate(time.Second)
	j.add(now.Add(-retention), Event{Kind: "stop"})
	for i := 0; i < maxRows+10; i++ {
		e := Event{Kind: "lobby_retry", Reason: "connection", Retries: i % 100, HTTPStatus: 503}
		j.add(now, e)
		j.add(now, e)
	}
	raw, ok := j.flush(now)
	if !ok || len(j.rows) != maxRows || j.rows[0].Retries != 10 || strings.Count(raw, "\n") != maxRows || len(raw) > maxFile {
		t.Fatal("count rotation or duplicate suppression failed")
	}
	j.load(now.Add(retention - time.Second))
	if len(j.rows) != maxRows {
		t.Fatal("unexpected early expiry")
	}
	j.trim(now.Add(retention))
	if !j.dirty || len(j.rows) != 0 {
		t.Fatal("seven-day boundary not enforced")
	}
	if raw, ok = j.flush(now.Add(retention)); !ok || raw != "" || readTestFile(t, filepath.Join(dir, current)) != "" {
		t.Fatal("expired records on disk")
	}
}

func TestManipulatedLog(t *testing.T) {
	profile := t.TempDir()
	dir := filepath.Join(profile, "diagnostics")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, current)
	now := time.Now().Unix()
	row := func(ts int64, body string) string { return fmt.Sprintf("{\"utcSeconds\":%d,%s}\n", ts, body) }
	secret := "Bearer SYNTHETIC_SECRET"
	raw := row(now, `"kind":"idle"`) + row(now, `"kind":"playing","note":"`+secret+`"`) +
		row(now, `"kind":"`+secret+`"`) + row(now, `"kind":"`+secret+`","kind":"stop"`) +
		row(now, `"kind":"lobby_retry","reason":"`+secret+`"`) + row(now, `"kind":"stop","retries":-1`) +
		row(now, `"kind":"stop","httpStatus":999`) + row(now-604801, `"kind":"signed_in"`) + row(now+600, `"kind":"session_error"`) + secret + strings.Repeat("x", 300)
	writeTestFile(t, path, raw)
	writeTestFile(t, filepath.Join(dir, pending), secret)
	r := Start(profile)
	defer r.Close()
	for _, e := range []Event{{Kind: secret}, {Kind: "playing", Reason: secret}, {Kind: "room_joined", Retries: 100}, {Kind: "lobby_retry", HTTPStatus: 99}} {
		r.Record(e)
	}
	text, ok := r.Snapshot()
	if !ok || strings.Count(text, "\n") != 2 || !strings.HasPrefix(text, row(now, `"kind":"idle"`)) || strings.Contains(text, secret) || readTestFile(t, path) != text {
		t.Fatal("expected exactly idle then start, canonical and safe")
	}
	if _, err := os.Stat(filepath.Join(dir, pending)); !os.IsNotExist(err) {
		t.Fatal("stale partial file remains")
	}
	// A local edit made during the session must not be included either.
	writeTestFile(t, path, secret)
	if got, ok := r.Snapshot(); !ok || got != text || readTestFile(t, path) != text {
		t.Fatal("on-disk edit imported")
	}
	if !r.Clear() {
		t.Fatal("clear failed")
	}
	r.Close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("close recreated cleared journal")
	}
}

func TestPreviewAndArchive(t *testing.T) {
	profile, other := t.TempDir(), t.TempDir()
	r := Start(profile)
	defer r.Close()
	if r.Prepare("10.0.0.1", "P2") != nil || r.Prepare("0.2.46", "P2\nprivate") != nil {
		t.Fatal("malformed metadata allowed")
	}
	r.Record(Event{Kind: "lobby_retry", Reason: "timeout", Retries: 2})
	p := r.Prepare("0.2.46", "P2")
	if !p.Valid() {
		t.Fatal("prepare")
	}
	r.Record(Event{Kind: "playing"})
	if _, ok := r.Snapshot(); !ok {
		t.Fatal("update")
	}
	existing := filepath.Join(other, "keep.zip")
	writeTestFile(t, existing, "keep")
	for _, dest := range []string{"relative.zip", existing, filepath.Join(profile, "bad.zip"), filepath.Join(other, "archive.cmd"), filepath.Join(other, "absent", "log.zip")} {
		if p.Save(dest, profile) {
			t.Fatal("unsafe or unavailable destination accepted")
		}
	}
	if readTestFile(t, existing) != "keep" {
		t.Fatal("existing file replaced")
	}
	path := filepath.Join(other, "local.ZIP")
	if !p.Save(path, profile) || p.Valid() {
		t.Fatal("single use ZIP")
	}
	f, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	files := map[string][]byte{}
	var preview strings.Builder
	for _, part := range f.File {
		rc, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[part.Name] = content
		fmt.Fprintf(&preview, "--- %s ---\n%s\n", part.Name, content)
	}
	if len(f.File) != 3 || preview.String() != p.Preview || strings.Contains(p.Preview, "playing") || !strings.Contains(p.Preview, "timeout") {
		t.Fatal("ZIP differs from the frozen preview")
	}
	var m manifest
	image, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(readTestFile(t, image)))
	if json.Unmarshal(files["manifest.json"], &m) != nil || m.Version != "0.2.46" || m.Build != "P2" || m.ExecutableSHA256 != fmt.Sprintf("%x", digest) {
		t.Fatal("invalid manifest")
	}
	sums := fmt.Sprintf("%x  manifest.json\n%x  events.jsonl\n", sha256.Sum256(files["manifest.json"]), sha256.Sum256(files["events.jsonl"]))
	if !bytes.Equal(files["SHA256SUMS.txt"], []byte(sums)) {
		t.Fatal("invalid checksums")
	}
	if !r.Clear() || !r.Clear() {
		t.Fatal("non-idempotent clear")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("external export removed")
	}
	expired := &Package{data: []byte{1}, expires: time.Now().Add(-time.Second)}
	if expired.Save(filepath.Join(other, "expired.zip"), profile) {
		t.Fatal("expired preview saved")
	}
}

func TestQueueAndStorageFailures(t *testing.T) {
	// A saturated writer must never cause backpressure on the caller.
	stalled := &Recorder{jobs: make(chan task, 1)}
	done := make(chan struct{})
	go func() {
		for i := 0; i < 10000; i++ {
			stalled.Record(Event{Kind: "idle"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("blocked on full queue")
	}
	profile := t.TempDir()
	dir := filepath.Join(profile, "diagnostics")
	if err := os.MkdirAll(filepath.Join(dir, pending), 0700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(dir, pending, "keep")
	writeTestFile(t, sentinel, "keep")
	r := Start(profile)
	defer r.Close()
	if _, ok := r.Snapshot(); ok || r.Clear() || readTestFile(t, sentinel) != "keep" {
		t.Fatal("non-file mishandled")
	}
}

func TestDeniedWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, current)
	writeTestFile(t, path, "untouched")
	// Read-only files deny replacement on Windows. POSIX requires a
	// non-writable parent directory for the equivalent denial.
	if runtime.GOOS != "windows" {
		path = dir
	}
	if err := os.Chmod(path, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0700)
	j := journal{dir: dir}
	j.add(time.Now(), Event{Kind: "playing"})
	if _, ok := j.flush(time.Now()); ok {
		if runtime.GOOS != "windows" && os.Geteuid() == 0 {
			t.Skip("root bypasses file permissions")
		}
		t.Fatal("unexpected write access")
	}
	if !j.dirty || readTestFile(t, filepath.Join(dir, current)) != "untouched" {
		t.Fatal("failed write lost previous file")
	}
}

func TestRedirectedDirectory(t *testing.T) {
	profile, other := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(other, current), "untouched")
	if err := os.Symlink(other, filepath.Join(profile, "diagnostics")); err != nil {
		t.Skip("symlink creation unavailable")
	}
	r := Start(profile)
	defer r.Close()
	if _, ok := r.Snapshot(); ok || r.Clear() || readTestFile(t, filepath.Join(other, current)) != "untouched" {
		t.Fatal("followed redirected journal")
	}
}
