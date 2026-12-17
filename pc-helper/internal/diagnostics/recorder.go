// Package diagnostics records a small set of local state changes. There is
// deliberately no method accepting error messages, log lines or payloads.
package diagnostics

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"bngpilot/pc-helper/internal/gamepath"
)

const (
	maxRows   = 2048
	maxFile   = 512 << 10 // current file and replacement together never exceed 1 MiB
	retention = 7 * 24 * time.Hour
	current   = "events.jsonl"
	pending   = "events.pending"
)

// Event is checked both before enqueueing and after reading prior sessions.
// Neither Kind nor Reason is free text. Unknown fields or alternate encodings
// in a modified file never make it into a new log or a preview.
type Event struct {
	Kind       string `json:"kind"`
	Reason     string `json:"reason,omitempty"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	Retries    int    `json:"retries,omitempty"`
}

func (e Event) valid() bool {
	switch e.Kind {
	case "start", "stop", "signed_in", "signed_out", "session_error", "client_error",
		"portal_ready", "portal_unavailable", "lobby_offline", "lobby_connecting",
		"lobby_retry", "lobby_connected", "room_joined", "idle", "preparing", "setup",
		"starting", "playing", "finishing", "returned", "network_error":
	default:
		return false
	}
	switch e.Reason {
	case "", "name_busy", "refused", "protocol", "timeout", "dns", "eof", "connection", "limit", "other":
	default:
		return false
	}
	return (e.HTTPStatus == 0 || e.HTTPStatus >= 100 && e.HTTPStatus <= 599) && e.Retries >= 0 && e.Retries <= 99
}

type entry struct {
	UTC int64 `json:"utcSeconds"`
	Event
}

type task struct {
	event   Event
	command string
	reply   chan result
}
type result struct {
	text string
	ok   bool
}

// The worker exclusively owns the on-disk state. A slow or read-only disk
// can lose diagnostic events but can never delay a game action.
type Recorder struct {
	jobs chan task
	done chan struct{}
}

func Start(profile string) *Recorder {
	r := &Recorder{jobs: make(chan task, 128), done: make(chan struct{})}
	go r.run(&journal{dir: filepath.Join(profile, "diagnostics")})
	r.Record(Event{Kind: "start"})
	return r
}

func (r *Recorder) Record(e Event) {
	if r == nil || !e.valid() {
		return
	}
	select {
	case r.jobs <- task{event: e}:
	default:
	}
}

func (r *Recorder) request(command string) result {
	if r == nil {
		return result{}
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	response := make(chan result, 1)
	select {
	case r.jobs <- task{command: command, reply: response}:
	case <-r.done:
		return result{}
	case <-timer.C:
		return result{}
	}
	select {
	case result := <-response:
		return result
	case <-r.done:
		return result{}
	case <-timer.C:
		return result{}
	}
}

func (r *Recorder) Snapshot() (string, bool) {
	out := r.request("preview")
	return out.text, out.ok
}

func (r *Recorder) Clear() bool { return r.request("clear").ok }
func (r *Recorder) Close()      { r.request("close") }

func (r *Recorder) run(log *journal) {
	defer close(r.done)
	log.load(time.Now())
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case job := <-r.jobs:
			now := time.Now()
			switch job.command {
			case "clear":
				job.reply <- result{ok: log.clear()}
			case "preview":
				text, ok := log.flush(now)
				job.reply <- result{text, ok}
			case "close":
				if len(log.rows) > 0 {
					log.add(now, Event{Kind: "stop"})
					log.flush(now)
				}
				return
			default:
				log.add(now, job.event)
			}
		case <-ticker.C:
			log.trim(time.Now())
			if log.dirty {
				log.flush(time.Now())
			}
		}
	}
}

type journal struct {
	dir   string
	rows  []entry
	dirty bool
}

func (j *journal) add(now time.Time, e Event) {
	if len(j.rows) > 0 && j.rows[len(j.rows)-1].Event == e && e.Kind != "start" {
		return
	}
	j.rows = append(j.rows, entry{now.Unix(), e})
	if len(j.rows) > maxRows {
		j.rows = j.rows[len(j.rows)-maxRows:]
	}
	j.dirty = true
}

func (j *journal) trim(now time.Time) {
	lower, upper := now.Add(-retention).Unix(), now.Unix()
	keep := j.rows[:0]
	for _, v := range j.rows {
		if v.UTC > lower && v.UTC <= upper && v.Event.valid() {
			keep = append(keep, v)
		}
	}
	if len(keep) != len(j.rows) {
		j.dirty = true
	}
	j.rows = keep
}

// Local paths only. Never traverse a junction, remove a tree or append to
// a file that another program might have replaced with a hard link.
func regularOrMissing(name string) bool {
	if !gamepath.IsLocal(name) {
		return false
	}
	info, err := os.Lstat(name)
	return os.IsNotExist(err) || err == nil && info.Mode().IsRegular()
}

func removeFile(name string) bool {
	if !regularOrMissing(name) {
		return false
	}
	err := os.Remove(name)
	return err == nil || os.IsNotExist(err)
}

func (j *journal) clear() bool {
	j.rows = nil
	j.dirty = false
	if !gamepath.IsLocal(j.dir) {
		return false
	}
	a := removeFile(filepath.Join(j.dir, current))
	b := removeFile(filepath.Join(j.dir, pending))
	return a && b
}

func (j *journal) load(now time.Time) {
	name := filepath.Join(j.dir, current)
	if !gamepath.IsLocal(j.dir) || !regularOrMissing(name) {
		return
	}
	// A previous crash may have left a partial replacement, never import it.
	removeFile(filepath.Join(j.dir, pending))
	f, err := os.Open(name)
	if err != nil {
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	f.Close()
	if err != nil || len(data) > maxFile {
		return
	}
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if len(line) == 0 || len(line) > 256 {
			continue
		}
		var row entry
		if json.Unmarshal(line, &row) != nil || !row.Event.valid() {
			continue
		}
		encoded, err := json.Marshal(row)
		if err != nil || !bytes.Equal(encoded, line) {
			continue
		}
		j.rows = append(j.rows, row)
	}
	j.trim(now)
	if len(j.rows) > maxRows {
		j.rows = j.rows[len(j.rows)-maxRows:]
	}
	j.dirty = true
}

func (j *journal) flush(now time.Time) (string, bool) {
	j.trim(now)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, row := range j.rows {
		if enc.Encode(row) != nil || buf.Len() > maxFile {
			return "", false
		}
	}
	name, tmp := filepath.Join(j.dir, current), filepath.Join(j.dir, pending)
	if !gamepath.IsLocal(j.dir) || os.MkdirAll(j.dir, 0700) != nil || !regularOrMissing(name) || !removeFile(tmp) {
		return "", false
	}
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", false
	}
	_, writeErr := f.Write(buf.Bytes())
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil || !regularOrMissing(tmp) || !regularOrMissing(name) || os.Rename(tmp, name) != nil {
		removeFile(tmp)
		return "", false
	}
	j.dirty = false
	return buf.String(), true
}
