// Package report holds the report of a round for a match and delivers it to
// the portal: each match keeps exactly one report, and only that report is
// repeated while the portal has not confirmed it.
package report

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/statefile"
	"bngpilot/pc-helper/internal/w2file"
)

// State of a held report.
type State string

const (
	Pending  State = "pending"  // not confirmed yet; the same report may be repeated
	Accepted State = "accepted" // the portal confirmed it
	Rejected State = "rejected" // the portal refused it for good
)

var (
	// ErrDifferentReport means another report is already held for the match.
	ErrDifferentReport = errors.New("Für diese Begegnung ist bereits eine andere Meldung festgehalten; das Programm sendet nur diese eine.")
	// ErrNoReport means nothing was held for the match.
	ErrNoReport = errors.New("Für diese Begegnung ist keine Meldung festgehalten.")
	// ErrOtherPortal means the held report belongs to another portal.
	ErrOtherPortal  = errors.New("Die festgehaltene Meldung gehört zu einem anderen Portal und wird nicht dorthin gesendet.")
	ErrOtherAccount = errors.New("Die festgehaltene Meldung gehört zu einem anderen Konto.")
	// ErrPending means the portal has not confirmed the report yet.
	ErrPending = errors.New("Das Portal hat die Meldung noch nicht bestätigt; sie bleibt festgehalten und wird wiederholt.")
)

// Entry is the one report held for a match and what the portal answered.
type Entry struct {
	Account    string    `json:"account,omitempty"`
	MatchID    string    `json:"matchId"`
	Game       string    `json:"game"`
	Portal     string    `json:"portal"`
	Winner     string    `json:"winner"`
	Seconds    int       `json:"seconds"`
	CapturedAt time.Time `json:"capturedAt"`
	Attempts   int       `json:"attempts"`
	State      State     `json:"state"`
	HTTPStatus int       `json:"httpStatus"`
	Receipt    string    `json:"receipt"`
	Message    string    `json:"message"`
	UpdatedAt  time.Time `json:"updatedAt"`
	RetryAt    time.Time `json:"retryAt,omitzero"` // earliest next POST, survives restart
}

// A legacy report is not proof of ownership, even when both players have
// the same match in their Home. Assign it explicitly before using it.
func (e Entry) ForAccount(account string) bool {
	return strings.EqualFold(e.Account, account)
}

// Report is the content of the entry as it is sent.
func (e Entry) Report() w2file.Report { return w2file.Report{Winner: e.Winner, Seconds: e.Seconds} }

type ledgerFile struct {
	Version int     `json:"version"`
	Reports []Entry `json:"reports"`
}

// Ledger stores the held reports of one helper installation.
type Ledger struct {
	path string
	mu   sync.Mutex
	byID map[string]Entry
}

// Open reads the ledger, or starts an empty one when the file is missing.
func Open(path string) (*Ledger, error) {
	l := &Ledger{path: path, byID: map[string]Entry{}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	var file ledgerFile
	if err := json.Unmarshal(raw, &file); err != nil || file.Version != 1 {
		return nil, fmt.Errorf("Die Meldungsliste %s ist beschädigt; sie wird nicht überschrieben.", filepath.Base(path))
	}
	for _, entry := range file.Reports {
		if !valid(entry) {
			return nil, fmt.Errorf("Die Meldungsliste %s enthält eine unlesbare Meldung.", filepath.Base(path))
		}
		if _, twice := l.byID[entry.MatchID]; twice || entry.MatchID == "" {
			return nil, fmt.Errorf("Die Meldungsliste %s enthält eine doppelte Meldung.", filepath.Base(path))
		}
		l.byID[entry.MatchID] = entry
	}
	return l, nil
}

func valid(entry Entry) bool {
	if entry.State != Pending && entry.State != Accepted && entry.State != Rejected {
		return false
	}
	if entry.Seconds < 0 || entry.Seconds > 86400 || entry.Attempts < 0 {
		return false
	}
	return entry.Winner == "pc" || entry.Winner == "android" || entry.Winner == "draw"
}

// Path is the file the ledger is stored in.
func (l *Ledger) Path() string { return l.path }

// Entry returns the report held for a match.
func (l *Ledger) Entry(matchID string) (Entry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.byID[matchID]
	return entry, ok
}

// Hold records the report of a round for a match before it is sent. A second
// call with the same content returns the held report; other content is refused
// so that the portal never receives two different reports for a match.
func (l *Ledger) Hold(matchID, game, portalURL string, report w2file.Report, now time.Time) (Entry, error) {
	return l.HoldFor("", matchID, game, portalURL, report, now)
}

// HoldFor binds the local report to the account that played the round.
func (l *Ledger) HoldFor(account, matchID, game, portalURL string, report w2file.Report, now time.Time) (Entry, error) {
	if !valid(Entry{Winner: report.Winner, Seconds: report.Seconds, State: Pending}) || matchID == "" {
		return Entry{}, errors.New("Diese Meldung kann nicht festgehalten werden.")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if entry, ok := l.byID[matchID]; ok {
		switch {
		case entry.Portal != portalURL:
			return Entry{}, ErrOtherPortal
		case !entry.ForAccount(account):
			return Entry{}, ErrOtherAccount
		case entry.Winner == report.Winner && entry.Seconds == report.Seconds:
			return entry, nil
		default:
			return Entry{}, ErrDifferentReport
		}
	}
	entry := Entry{
		Account: account, MatchID: matchID, Game: game, Portal: portalURL, Winner: report.Winner, Seconds: report.Seconds,
		CapturedAt: now, State: Pending, UpdatedAt: now,
	}
	if err := l.store(entry); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// Assign binds precisely the unmodified legacy entry the player reviewed.
// Any competing change invalidates the confirmation.
func (l *Ledger) Assign(expected Entry, account string) (Entry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.byID[expected.MatchID]
	if !ok || entry != expected || entry.State != Pending || entry.Account != "" || account == "" {
		return Entry{}, ErrOtherAccount
	}
	entry.Account = account
	if err := l.store(entry); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// store replaces or adds an entry and saves the ledger. The caller holds the lock.
func (l *Ledger) store(entry Entry) error {
	updated := make(map[string]Entry, len(l.byID)+1)
	for id, value := range l.byID {
		updated[id] = value
	}
	updated[entry.MatchID] = entry
	file := ledgerFile{Version: 1}
	for _, value := range updated {
		file.Reports = append(file.Reports, value)
	}
	sort.Slice(file.Reports, func(i, j int) bool { return file.Reports[i].CapturedAt.Before(file.Reports[j].CapturedAt) })
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	temporary := l.path + ".tmp"
	if err := os.WriteFile(temporary, raw, 0o600); err != nil {
		return err
	}
	if err := statefile.Replace(temporary, l.path); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	l.byID = updated
	return nil
}

// Pending lists the reports for a portal that wait for confirmation, oldest first.
func (l *Ledger) Pending(portalURL string) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var pending []Entry
	for _, entry := range l.byID {
		if entry.State == Pending && entry.Portal == portalURL {
			pending = append(pending, entry)
		}
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].CapturedAt.Before(pending[j].CapturedAt) })
	return pending
}

// All lists every entry, oldest first.
func (l *Ledger) All() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	all := make([]Entry, 0, len(l.byID))
	for _, entry := range l.byID {
		all = append(all, entry)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].CapturedAt.Before(all[j].CapturedAt) })
	return all
}

// Longer waits are left in the ledger. Never shorten a server deadline to
// fit the CLI's synchronous retry budget.
const maxInlineWait = time.Minute

// Client is the narrow portal capability needed to deliver held reports. The
// concrete portal.Client and the clientapp adapter both satisfy it; keeping the
// seam here avoids coupling durable delivery to unrelated portal operations.
type Client interface {
	Portal() string
	PCReport(context.Context, string, string, w2file.Report) (portal.Receipt, error)
}

// Deliverer sends held reports to the portal.
type Deliverer struct {
	Account string
	// ConflictHome checks a lost host receipt without issuing a second POST.
	// Leave nil for clients without the authenticated Home API.
	ConflictHome func(context.Context, string) (portal.Home, error)
	// StillCurrent is checked again after every backoff. The desktop may
	// switch or end the session while the worker is asleep.
	StillCurrent func() bool
	Client       Client
	Ledger       *Ledger
	Attempts     int             // sends per call; 0 means 4
	Backoff      []time.Duration // waits between the sends; 0 means 2 s, 5 s, 10 s
	Sleep        func(context.Context, time.Duration) error
	Now          func() time.Time
	Notify       func(Entry, string) // progress for the player
}

func (d *Deliverer) attempts() int {
	if d.Attempts > 0 {
		return d.Attempts
	}
	return 4
}

func (d *Deliverer) backoff(attempt int) time.Duration {
	if attempt < len(d.Backoff) && d.Backoff[attempt] > 0 {
		return d.Backoff[attempt]
	}
	if attempt < 3 {
		return []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second}[attempt]
	}
	return 10 * time.Second
}

func (d *Deliverer) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d *Deliverer) notify(entry Entry, text string) {
	if d.Notify != nil {
		d.Notify(entry, text)
	}
}

// Deliver sends the held report of a match until the portal confirms it,
// refuses it for good, or the attempts of this call run out. While the portal
// is unreachable, rate limiting or failing, only the held report is repeated.
func (d *Deliverer) Deliver(ctx context.Context, matchID, token string) (Entry, error) {
	entry, ok := d.Ledger.Entry(matchID)
	if !ok {
		return Entry{}, ErrNoReport
	}
	if entry.Portal != d.Client.Portal() {
		return Entry{}, ErrOtherPortal
	}
	if !entry.ForAccount(d.Account) {
		return Entry{}, ErrOtherAccount
	}
	if entry.State != Pending {
		return entry, nil
	}
	if entry.RetryAt.After(d.now()) {
		d.notify(entry, fmt.Sprintf("Die Meldung bleibt bis mindestens %s gespeichert.", entry.RetryAt.Local().Format("02.01.2006 15:04:05")))
		return entry, ErrPending
	}
	if entry.HTTPStatus == http.StatusConflict && entry.Account != "" {
		return d.checkConflict(ctx, entry, token)
	}
	attempts := d.attempts()
	for attempt := 0; attempt < attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return entry, err
		}
		if d.StillCurrent != nil && !d.StillCurrent() {
			return entry, ErrPending
		}
		// Count the attempt before sending: a crash must not hide a send.
		entry.RetryAt = time.Time{}
		entry.Attempts++
		entry.UpdatedAt = d.now()
		if err := d.Ledger.record(entry); err != nil {
			return entry, err
		}
		d.notify(entry, fmt.Sprintf("Sende die Meldung an das Portal (Versuch %d von %d) …", attempt+1, attempts))
		receipt, err := d.Client.PCReport(ctx, token, entry.MatchID, entry.Report())
		if err == nil {
			entry.State, entry.HTTPStatus, entry.Receipt, entry.Message = Accepted, 200, receipt.Status, ""
			entry.UpdatedAt = d.now()
			if err := d.Ledger.record(entry); err != nil {
				return entry, err
			}
			d.notify(entry, fmt.Sprintf("Das Portal hat die Meldung bestätigt (%s).", receipt.Status))
			return entry, nil
		}
		var answer *portal.APIError
		final := errors.As(err, &answer) && !answer.Retryable
		if final && answer.Status == http.StatusConflict && d.ConflictHome != nil && entry.Account != "" {
			return d.checkConflict(ctx, entry, token)
		}
		// If cancellation races an actual response, save the requested
		// pause before shutting down.
		needsPause := answer != nil && answer.Retryable && (answer.RetryAfter > 0 || answer.Status == http.StatusTooManyRequests)
		if ctxErr := ctx.Err(); ctxErr != nil && !needsPause {
			return entry, ctxErr
		}
		if answer != nil && answer.Status == 401 && entry.Account != "" {
			// An expired token says nothing about the result. Retry only
			// after the same player has signed in again.
			entry.HTTPStatus, entry.Message = 401, "Bitte erneut anmelden."
			if err := d.Ledger.record(entry); err != nil {
				return entry, err
			}
			d.notify(entry, entry.Message)
			return entry, ErrPending
		}
		if final {
			entry.State, entry.HTTPStatus, entry.Message = Rejected, answer.Status, answer.Message
			if entry.Message == "" {
				entry.Message = fmt.Sprintf("Status %d", answer.Status)
			}
			entry.UpdatedAt = d.now()
			if err := d.Ledger.record(entry); err != nil {
				return entry, err
			}
			d.notify(entry, fmt.Sprintf("Das Portal hat die Meldung endgültig abgelehnt (%d): %s", answer.Status, entry.Message))
			return entry, nil
		}
		entry.HTTPStatus, entry.Message = 0, "Keine Antwort vom Portal."
		if errors.As(err, &answer) {
			entry.HTTPStatus = answer.Status
			entry.Message = answer.Message
			if entry.Message == "" {
				entry.Message = fmt.Sprintf("Status %d", answer.Status)
			}
		}
		entry.UpdatedAt = d.now()
		wait := d.backoff(attempt)
		if needsPause {
			// A repeated short hint must not reset the local backoff.
			wait = max(wait, answer.RetryAfter, d.backoff(max(0, entry.Attempts-1)))
			entry.RetryAt = entry.UpdatedAt.Add(wait).UTC()
		}
		if err := d.Ledger.record(entry); err != nil {
			return entry, err
		}
		if attempt+1 >= attempts || wait > maxInlineWait || ctx.Err() != nil {
			d.notify(entry, fmt.Sprintf("Die Meldung konnte nicht übertragen werden (%s). Sie bleibt festgehalten.", entry.Message))
			if ctx.Err() != nil {
				return entry, ctx.Err()
			}
			return entry, ErrPending
		}
		d.notify(entry, fmt.Sprintf("Die Übertragung ist vorübergehend fehlgeschlagen (%s). Dieselbe Meldung wird in %s wiederholt …",
			entry.Message, wait.Round(time.Second)))
		sleep := d.Sleep
		if sleep == nil {
			sleep = func(ctx context.Context, d time.Duration) error {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(d):
					return nil
				}
			}
		}
		if err := sleep(ctx, wait); err != nil {
			return entry, err
		}
	}
	return entry, ErrPending
}

// record saves a changed entry under the ledger's lock.
func (l *Ledger) record(entry Entry) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.store(entry)
}
