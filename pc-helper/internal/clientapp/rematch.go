package clientapp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

// RematchView is returned to the initiating caller only. Its IDs refer to
// matches in the same response. A list of several IDs requires a choice.
type RematchView struct {
	PreviousID string   `json:"previousId"`
	MatchIDs   []string `json:"matchIds"`
	Unverified bool     `json:"unverified,omitempty"`
}

type rematchSource struct {
	request portal.MatchRequest
	role    string
	game    string
}

// A guard also covers invitations found before any POST. Disappearing rows
// must neither enable another POST nor make an unrelated ID look definitive.
type rematchGuard struct {
	tag       string
	source    rematchSource
	alias     string // other entry point for the same linked invitation
	bestOf    int    // zero for an ordinary invitation, one or three for a linked rematch
	posted    bool
	receipt   string // authoritative ID from a successful POST
	recovered string // unique match seen without an authoritative receipt
	manual    bool   // no unique ID before an ambiguous lookup
	blocked   bool   // conflicting IDs, invalid receipt or stale open match
	friendly  bool   // a source explicitly marked unrated cannot become a regular rematch
}

var errNoRematch = errors.New("Nur bestätigte Ligapartien erlauben eine direkte Revanche. Eine Turnierneuansetzung verwaltet die Turnierleitung.")
var errNoLinkedRematch = errors.New("Dieses Portal unterstützt keine verknüpfte Liga-Revanche.")
var errFriendlyRematch = errors.New("Wähle für ein weiteres Freundschaftsspiel die Einladung ohne Wertung.")

type linkedRematchAPI interface {
	openSeriesAPI
	LinkedRematchChecked(context.Context, string, portal.Match, int, func(series, last string) bool) (portal.MatchCreated, error)
}

// An older Home can omit the flag, and an already selected source can
// leave the recent list. Retain positive evidence across both reads and
// both aliases of a linked series. Never replace an existing receipt.
// Like bindRematch, this requires the foreground command semaphore.
func (c *Controller) rememberFriendlySources(prefix string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, m := range c.matches {
		if !m.Friendly || m.State != "confirmed" || !c.verifiedMatches[m.ID] {
			continue
		}
		key := prefix + m.ID
		if c.rematches[key] == nil {
			c.rematches[key] = &rematchGuard{}
		}
		c.rematches[key].friendly = true
		c.rematches[key].blocked = true
	}
}

// A series may be selected via its first or deciding round. Bind both
// cards to one attempt once the portal has proved the exact association.
// Like rematch, this runs synchronously under the command semaphore.
func (c *Controller) bindRematch(g *rematchGuard, prefix, selected, series, last string) bool {
	if !matchIDPattern.MatchString(series) || !matchIDPattern.MatchString(last) ||
		(selected != series && selected != last) {
		return false
	}
	if series == last {
		return true
	}
	other := series
	if selected == series {
		other = last
	}
	if prior := c.rematches[prefix+other]; prior != nil {
		if prior.friendly {
			// The adapter has established that these are the two ends
			// of the same series. Keep both out of the ordinary path.
			g.friendly, g.blocked = true, true
		}
		return false
	}
	g.alias = prefix + other
	c.rematches[g.alias] = g
	return true
}

func (c *Controller) forgetRematch(key string, g *rematchGuard) {
	delete(c.rematches, key)
	if g.alias != "" && c.rematches[g.alias] == g {
		delete(c.rematches, g.alias)
	}
}

const checkRematch = "Prüfe die Begegnungen im Portal. Die Revanche lässt sich nicht eindeutig zuordnen. Es wird keine weitere Einladung gesendet."

func findRematches(home portal.Home, oldID string, now time.Time, guard *rematchGuard) (rematchSource, []portal.Match, error) {
	var old portal.Match
	seen := make(map[string]bool, len(home.Matches))
	for _, m := range home.Matches {
		if !matchIDPattern.MatchString(m.ID) || seen[m.ID] || !strings.EqualFold(m.Self(), home.Player) ||
			strings.EqualFold(m.Host, m.Opponent) || strings.TrimSpace(m.Game) == "" {
			return rematchSource{}, nil, portal.ErrProtocol
		}
		seen[m.ID] = true
		if m.ID == oldID {
			old = m
		}
	}
	// Home includes the latest 30 matches plus pending matches. A successful
	// reservation can push the confirmed source off the end of that window.
	// Only a previously checked source may then be used for a read-only lookup.
	var source rematchSource
	if old.ID == "" && guard != nil && guard.posted && len(home.Matches) >= 30 {
		source = guard.source
	} else {
		if old.State != "confirmed" || old.Tournament {
			return rematchSource{}, nil, errNoRematch
		}
		if old.Friendly {
			return rematchSource{}, nil, errFriendlyRematch
		}
		other := old.Host
		if old.Role == portal.RoleHost {
			other = old.Opponent
		}
		req, err := validMatchRequest(other, old.Mode, old.Server, old.Room)
		if err != nil || !inviteName.MatchString(other) || !inviteRoom.MatchString(old.Room) || old.Room != req.Room {
			return rematchSource{}, nil, portal.ErrProtocol
		}
		source = rematchSource{req, old.Role, old.Game}
	}
	var found []portal.Match
	req := source.request
	other := req.Opponent
	for _, m := range home.Matches {
		if m.ID == oldID || m.Tournament || m.Mode != req.Mode || m.Server != req.Server || m.Room != req.Room ||
			(m.State != "reserved" && m.State != portal.StatePaired && m.State != portal.StateReported) {
			continue
		}
		if m.Role == portal.RoleHost && strings.EqualFold(m.Opponent, other) ||
			m.Role == portal.RoleGuest && strings.EqualFold(m.Host, other) {
			// An open state with an expired timestamp is inconsistent. Do
			// not create another invitation on the strength of such a list.
			if !m.Expires.After(now) {
				return rematchSource{}, nil, portal.ErrProtocol
			}
			found = append(found, m)
		}
	}
	return source, found, nil
}

// The portal's inviting account is always the next guest. A new host
// must claim the new invitation explicitly, even when roles stay the same.
func (c *Controller) Rematch(oldID string) Snapshot {
	return c.rematch(oldID, 0, 0)
}

// LinkedRematch requires the account revision of the card the player clicked.
// An unsupported format must never select the ordinary invitation path.
func (c *Controller) LinkedRematch(oldID string, bestOf int, accountRevision uint64) Snapshot {
	if bestOf != 1 && bestOf != 3 {
		return c.localActionError("Liga-Revanche wird geprüft …", "Wähle Best-of-1 oder Best-of-3.")
	}
	return c.rematch(oldID, bestOf, accountRevision)
}

func (c *Controller) rematch(oldID string, bestOf int, accountRevision uint64) Snapshot {
	if !c.beginAction("Revanche wird geprüft …") {
		return c.cancelled()
	}
	stored, restored, ok := c.session()
	if !ok || !inviteName.MatchString(stored.Player) || !matchIDPattern.MatchString(oldID) {
		return c.finish("Keine Revanche.", "Wähle eine abgeschlossene Begegnung.")
	}
	linked := bestOf != 0
	adapter, supported := c.portal.(linkedRematchAPI)
	if linked && !supported {
		return c.finish("Keine neue Einladung.", errNoLinkedRematch.Error())
	}
	active := func() bool {
		c.mu.RLock()
		defer c.mu.RUnlock()
		return c.ctx.Err() == nil && c.current != nil && *c.current == stored &&
			(!linked || accountRevision != 0 && c.accountRevision == accountRevision &&
				!c.pollPaused && !c.sessionExpired && c.verifiedMatches[oldID])
	}
	if linked && !active() {
		return c.finish("Keine neue Einladung.", "Aktualisiere die Anmeldung und prüfe die Begegnung erneut.")
	}
	now := c.runtime.now
	if now == nil {
		now = time.Now
	}
	prefix := strings.ToLower(stored.Player) + "/"
	key := prefix + oldID
	if c.rematches == nil {
		c.rematches = make(map[string]*rematchGuard)
	}
	c.rememberFriendlySources(prefix)
	guard := c.rematches[key]
	if guard != nil && guard.friendly {
		return c.finish("Keine neue Einladung.", errFriendlyRematch.Error())
	}
	if guard != nil && (guard.bestOf != bestOf || guard.alias == key) {
		return c.finish("Keine weitere Einladung.", "Prüfe zuerst die bereits gewählte Revanche unter „Begegnungen“.")
	}
	var original portal.Match
	refresh := func(prior *rematchGuard) (rematchSource, []portal.Match, error) {
		if !active() {
			return rematchSource{}, nil, portal.ErrProtocol
		}
		var source rematchSource
		var found []portal.Match
		var invalid error
		home, err := c.homeAndApply(stored.Token, func(h portal.Home) {
			if h.Player != stored.Player || !active() {
				invalid = portal.ErrProtocol
				return
			}
			source, found, invalid = findRematches(h, oldID, now(), prior)
			if invalid == nil || invalid == errNoRematch || invalid == errFriendlyRematch {
				c.setHome(stored, h, restored)
				c.rememberFriendlySources(prefix)
				if invalid == nil && guard != nil && guard.friendly {
					invalid = errFriendlyRematch
				}
			}
		})
		if err != nil {
			return rematchSource{}, nil, err
		}
		if !active() {
			return rematchSource{}, nil, portal.ErrProtocol
		}
		if linked && prior == nil && invalid == nil {
			// findRematches verified this exact, unique row. Pass the full
			// personal response, including roles and result, to the adapter.
			for _, m := range home.Matches {
				if m.ID == oldID {
					original = m
					break
				}
			}
		}
		return source, found, invalid
	}
	prior := guard
	tag := invitationSession(stored.Token)
	if guard != nil && guard.tag != tag {
		// A source missing from a full list can only be recovered in
		// the same session. A fresh login must prove the UUID again.
		prior = nil
	}
	source, found, err := refresh(prior)
	if unauthorized(err) && active() {
		return c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.")
	}
	if err == errNoRematch || err == errFriendlyRematch {
		return c.finish("Keine neue Einladung.", err.Error())
	}
	if errors.Is(err, portal.ErrProtocol) {
		if guard == nil {
			c.rematches[key] = &rematchGuard{bestOf: bestOf, blocked: true}
		}
		return c.finish("Einladung ungeklärt.", checkRematch)
	}
	if err != nil {
		return c.finish("Keine neue Einladung.", portalError(err))
	}

	first := guard == nil
	if first {
		note, seriesErr := c.rematchSeriesStatus(stored, oldID, source.request, linked)
		if !active() {
			return c.finish("Keine neue Einladung.", "Die Anmeldung hat sich geändert.")
		}
		if unauthorized(seriesErr) {
			return c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.")
		}
		if seriesErr != nil || note != "" {
			// A previously observed round must not turn into permission to
			// create a new one when it disappears from a later Home.
			if len(found) != 0 || note != "" {
				c.rematches[key] = &rematchGuard{tag: tag, source: source, bestOf: bestOf, blocked: true}
			}
			if errors.Is(seriesErr, errNoLinkedRematch) {
				return c.finish("Keine neue Einladung.", errNoLinkedRematch.Error())
			}
			if seriesErr != nil {
				return c.finish("Serienstand ungeklärt. Keine neue Einladung.", portalError(seriesErr))
			}
			return c.finish(note, "")
		}
		guard = &rematchGuard{tag: tag, source: source, bestOf: bestOf}
		c.rematches[key] = guard
		if linked && len(found) > 0 {
			guard.blocked = true
			return c.finish("Keine neue Einladung.", "Es gibt bereits eine offene Begegnung. Prüfe sie unter „Begegnungen“. Eine Verknüpfung ist nicht bestätigt.")
		}
	}
	if first && len(found) == 0 {
		// Record the attempt before sending. A disconnected HTTP reply
		// cannot tell us whether the server committed the invitation.
		guard.posted = true
		var created portal.MatchCreated
		var createErr error
		if linked {
			// Bound the full chain of personal reads and the one reservation.
			ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
			created, createErr = adapter.LinkedRematchChecked(ctx, stored.Token, original, bestOf, func(series, last string) bool {
				return active() && c.bindRematch(guard, prefix, oldID, series, last)
			})
			cancel()
			if guard.friendly {
				return c.finish("Keine neue Einladung.", errFriendlyRematch.Error())
			}
			if created.ID == "" && errors.Is(createErr, portal.ErrLinkedRematchNotSent) {
				c.forgetRematch(key, guard)
				if unauthorized(createErr) && active() {
					return c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.")
				}
				if errors.Is(createErr, portal.ErrLinkedRematchUnavailable) {
					return c.finish("Liga-Revanche nicht gesendet.", portal.ErrLinkedRematchUnavailable.Error())
				}
				return c.finish("Liga-Revanche nicht gesendet.", portalError(createErr))
			}
		} else {
			created, createErr = c.portal.CreateMatch(c.ctx, stored.Token, source.request)
		}
		// An explicit portal rejection permits another user-initiated attempt.
		// A timeout or broken reply is not evidence that the POST failed.
		var api *portal.APIError
		if created.ID == "" && errors.As(createErr, &api) {
			switch api.Status {
			case http.StatusBadRequest, http.StatusForbidden, http.StatusConflict, http.StatusTooManyRequests:
				c.forgetRematch(key, guard)
				return c.finish("Einladung abgelehnt.", portalError(createErr))
			case http.StatusUnauthorized:
				c.forgetRematch(key, guard)
			}
		}
		if unauthorized(createErr) && active() {
			return c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.")
		}
		if createErr == nil || created.ID != "" || errors.Is(createErr, portal.ErrProtocol) {
			if createErr != nil || !matchIDPattern.MatchString(created.ID) || created.ID == oldID {
				guard.blocked = true
				return c.finish("Einladung ungeklärt.", checkRematch)
			}
			guard.receipt = created.ID
		}
		source, found, err = refresh(guard)
		if guard.receipt == "" && (err != nil || len(found) == 0 || guard.source != source) {
			// A matching invitation appearing only on a later refresh could
			// be a replacement. It is unsafe to single it out as our own.
			guard.manual = true
		}
		if unauthorized(err) && active() {
			return c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.")
		}
		if err == errFriendlyRematch {
			return c.finish("Keine neue Einladung.", errFriendlyRematch.Error())
		}
		if err != nil {
			return c.finish("Einladung ungeklärt.", "Aktualisiere deine Begegnungen. Die Einladung wird nicht automatisch wiederholt.")
		}
		if len(found) == 0 && createErr != nil {
			return c.finish("Keine Einladung gefunden.", portalError(createErr))
		}
	}
	if guard.blocked || guard.source != source || !active() {
		return c.finish("Einladung ungeklärt.", checkRematch)
	}
	ids := make([]string, 0, len(found))
	// Both players can invite at the same instant. Offer both directions
	// explicitly, even if this client already received its own reservation ID.
	// The other player's invitation alone cannot prove our POST succeeded.
	var single portal.Match
	ownFound := !guard.posted
	for _, m := range found {
		// Only the linked receipt identifies the requested series. A
		// concurrent invitation in the opposite direction is independent.
		if linked && guard.receipt != "" && m.ID != guard.receipt {
			continue
		}
		// A friendly is a real open reservation and prevents a duplicate
		// POST. Never offer it as the result of a regular invitation.
		if m.Friendly {
			if m.ID == guard.recovered || m.ID == guard.receipt {
				guard.blocked = true
				return c.finish("Einladung ungeklärt.", checkRematch)
			}
			continue
		}
		if guard.posted && m.Role == portal.RoleGuest {
			if guard.receipt != "" && m.ID != guard.receipt {
				continue
			}
			ownFound = true
		}
		ids = append(ids, m.ID)
		single = m
	}
	if !ownFound {
		if guard.receipt == "" {
			guard.manual = true
		}
		return c.finish("Einladung ungeklärt.", checkRematch)
	}
	// Without a receipt, even one matching invitation might have been
	// created from a different session. Let the player inspect it first.
	unverified := guard.posted && guard.receipt == ""
	var reply Snapshot
	switch len(ids) {
	case 0:
		return c.finish("Keine weitere Einladung.", checkRematch)
	case 1:
		if guard.manual || guard.recovered != "" && guard.recovered != single.ID {
			return c.finish("Auswahl erforderlich.", checkRematch)
		}
		guard.recovered = single.ID
		if unverified {
			reply = c.finish("Die Portalantwort fehlt. Prüfe die mögliche Revanche.", "")
		} else {
			reply = c.finish("Revanche · "+single.Game+" · "+portal.StateText(single.State), "")
		}
	default:
		guard.manual = guard.recovered == "" && guard.receipt == ""
		reply = c.finish("Mehrere offene Begegnungen. Wähle die passende Begegnung aus der Liste.", "")
	}
	// finish already published a snapshot without this action-specific field.
	if active() && reply.Auth.SignedIn && reply.Auth.Player == stored.Player {
		reply.Rematch = &RematchView{PreviousID: oldID, MatchIDs: ids, Unverified: unverified}
	}
	return reply
}
