package clientapp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

// Previous and OwnSeekRevision identify the listing shown to this session.
// The change identifier used to verify the write never enters the UI.
type OwnSeekRequest struct {
	Mode            string    `json:"mode"`
	Server          string    `json:"server"`
	Room            string    `json:"room"`
	BestOf          int       `json:"bestOf"`
	AccountRevision uint64    `json:"accountRevision"`
	OwnSeekRevision string    `json:"ownSeekRevision,omitempty"`
	Previous        *SeekView `json:"previous"`
}

type checkedSeekAPI interface {
	ChangeSeekChecked(context.Context, string, portal.Home, string, *portal.SeekRequest) (portal.Receipt, error)
}

func (c *Controller) setOwnSeekLocked(own *SeekView, revision string) {
	c.ownSeek = own
	c.ownSeekRevision = revision
	c.ownSeekChecked = c.ownSeekChecked || revision != ""
}

// Internal callers of the former single-game commands have no UI request.
// Keep them on the same conditional path once the portal has advertised it.
func (c *Controller) currentOwnSeek() (OwnSeekRequest, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return OwnSeekRequest{AccountRevision: c.accountRevision, Previous: cloneSeek(c.ownSeek),
		OwnSeekRevision: c.ownSeekRevision}, c.ownSeekChecked
}

const (
	ownSeekChanged     = "Deine Suche hat sich geändert. Prüfe den aktuellen Stand."
	ownSeekUnconfirmed = "Die Änderung ist nicht bestätigt. Aktualisiere deine Suche, bevor du es erneut versuchst."
	ownSeekNoLeague    = "Dieses Portal unterstützt keine Suche nach einer Serie auf zwei Siege."
	ownSeekUnknown     = "Die Suche ist aktiv. Das Portal bestätigt die Serienlänge nicht."
)

var ownSeekRoom = regexp.MustCompile(`^[ -~]{1,19}$`)

func sameOwnSeek(a, b *SeekView) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func (q OwnSeekRequest) validate(stop bool) (portal.SeekRequest, string) {
	if q.AccountRevision == 0 {
		return portal.SeekRequest{}, ownSeekChanged
	}
	if stop {
		if q.Previous == nil || q.Mode != "" || q.Server != "" || q.Room != "" || q.BestOf != 0 {
			return portal.SeekRequest{}, ownSeekChanged
		}
		return portal.SeekRequest{}, ""
	}
	r, err := validSeekRequest(q.Mode, q.Server, q.Room)
	if err != nil {
		return portal.SeekRequest{}, err.Error()
	}
	if r.Room != q.Room || !ownSeekRoom.MatchString(r.Room) {
		return portal.SeekRequest{}, "1 bis 19 ASCII-Zeichen, ohne Leerzeichen am Anfang oder Ende"
	}
	if q.BestOf != 1 && q.BestOf != 3 {
		return portal.SeekRequest{}, ownSeekChanged
	}
	r.BestOf = q.BestOf
	return r, ""
}

// ChangeOwnSeek handles every public search mutation exposed to Wails.
// A stale form must never replace a different search, even on the same
// account. The portal receipt does not include the accepted terms.
func (c *Controller) ChangeOwnSeek(q OwnSeekRequest, stop bool) Snapshot {
	q.Previous = cloneSeek(q.Previous)
	status, success, receipt := "Öffentliche Suche wird gestartet …", "Öffentliche Suche aktualisiert.", "seeking"
	if stop {
		status, success, receipt = "Öffentliche Suche wird beendet …", "Öffentliche Suche beendet.", "stopped"
	}
	request, problem := q.validate(stop)
	if problem != "" {
		return c.localActionError(status, problem)
	}
	if !c.beginAction(status) {
		return c.cancelled()
	}
	fail := func(message string) Snapshot { return c.finish("Aktion nicht ausgeführt.", message) }
	stored, restored, signedIn := c.session()
	active := func() bool { return c.activeAccountRevision(stored, q.AccountRevision) }
	unchanged := func() bool {
		c.mu.RLock()
		defer c.mu.RUnlock()
		return c.verifiedMatches != nil && sameOwnSeek(c.ownSeek, q.Previous) &&
			c.ownSeekRevision == q.OwnSeekRevision && (!c.ownSeekChecked || q.OwnSeekRevision != "")
	}
	if !signedIn || stored.Player == "" || !active() || !unchanged() {
		return fail(ownSeekChanged)
	}
	beforeError := func(err error) Snapshot {
		if unauthorized(err) {
			return c.finishExpired("Die Sitzung ist abgelaufen oder ungültig. Bitte melde dich erneut an.")
		}
		return fail(portalError(err))
	}
	if request.BestOf == 3 {
		// A non-league portal can silently ignore bestOf, even when it
		// supports checked acceptance of a single search.
		api, ok := c.portal.(openSeriesAPI)
		if !ok {
			return fail(ownSeekNoLeague)
		}
		ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
		series, err := api.OpenRoundSeries(ctx, stored.Token, request.Mode)
		cancel()
		if err != nil {
			return beforeError(err)
		}
		if series == nil {
			return fail(ownSeekNoLeague)
		}
	}
	home, err := c.accountHome(stored, restored)
	if err != nil {
		return beforeError(err)
	}
	if !active() || !home.ValidOwnSeek() || home.OwnSeekRevision != q.OwnSeekRevision || !unchanged() {
		return fail(ownSeekChanged)
	}

	// Never retry, even if the checked endpoint disappears between calls.
	var answer portal.Receipt
	var change string
	if home.OwnSeekRevision != "" {
		adapter, ok := c.portal.(checkedSeekAPI)
		if !ok {
			return fail(ownSeekChanged)
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return fail(ownSeekUnconfirmed)
		}
		change = hex.EncodeToString(nonce[:])
		var next *portal.SeekRequest
		if !stop {
			next = &request
		}
		answer, err = adapter.ChangeSeekChecked(c.ctx, stored.Token, home, change, next)
	} else if stop {
		answer, err = c.portal.StopSeek(c.ctx, stored.Token)
	} else {
		answer, err = c.portal.Seek(c.ctx, stored.Token, request)
	}
	var api *portal.APIError
	if errors.As(err, &api) && api.Status >= http.StatusBadRequest && api.Status < http.StatusInternalServerError {
		if change != "" && api.Status == http.StatusPreconditionFailed {
			if active() {
				if _, refreshErr := c.accountHome(stored, restored); unauthorized(refreshErr) {
					return beforeError(refreshErr)
				}
			}
			return fail(ownSeekChanged)
		}
		return beforeError(err)
	}
	uncertain := func() Snapshot { return c.finish("Suche nicht bestätigt.", ownSeekUnconfirmed) }
	if !active() {
		return uncertain()
	}
	after, readErr := c.accountHome(stored, restored)
	if unauthorized(readErr) {
		return c.finishExpired("Die Sitzung ist abgelaufen oder ungültig. Bitte melde dich erneut an.")
	}
	// Only an interrupted response may be replaced by independent evidence
	// from Home. An explicit rejection or malformed receipt is not success.
	lost := errors.Is(err, portal.ErrNetwork) || errors.Is(err, context.DeadlineExceeded)
	if readErr != nil || !active() || !after.ValidOwnSeek() || !lost && (err != nil || answer.Status != receipt) {
		return uncertain()
	}
	if (change == "") != (after.OwnSeekRevision == "") ||
		change != "" && (after.OwnSeekRevision == home.OwnSeekRevision || after.OwnSeekChange != change) {
		return uncertain()
	}
	s := after.OwnSeek
	if stop {
		if s != nil {
			return uncertain()
		}
	} else {
		// Checked renewals can share a millisecond. Only legacy portals
		// depend on a strictly newer timestamp as evidence of the write.
		if s == nil || s.Mode != request.Mode || s.Server != request.Server || s.Room != request.Room ||
			s.Renewed <= 0 || q.Previous != nil && (s.Renewed < q.Previous.Renewed ||
			change == "" && s.Renewed == q.Previous.Renewed) {
			return uncertain()
		}
		if s.BestOf == 0 {
			if change != "" && request.BestOf == 3 {
				return uncertain()
			}
			return c.finish(ownSeekUnknown, "")
		}
		if s.BestOf != request.BestOf {
			return uncertain()
		}
	}
	return c.finish(success, "")
}
