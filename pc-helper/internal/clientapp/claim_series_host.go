package clientapp

import (
	"errors"
	"time"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/session"
)

// A series read is not permission to post. Only an explicit successful
// Refresh can corroborate the displayed reservation for the same account.
// These offers live under the commands semaphore, never in a snapshot.
type seriesHostOffer struct {
	seriesRound
	previous  *seriesRound // present only when offered from a confirmed result
	revision  uint64
	expires   string
	refreshed bool
}

func seriesHostReady(m MatchView, state string) bool {
	until, err := time.Parse(time.RFC3339Nano, m.Expires)
	if err != nil || !until.After(time.Now()) || m.State != state || m.Role != portal.RoleHost ||
		m.AppPaired || m.HostState == portal.PresenceClosed || m.Tournament {
		return false
	}
	if state == "reserved" {
		return hasAction(m.Actions, "claim-host")
	}
	return m.Mode == "bng" && hasAction(m.Actions, "observe") ||
		m.Mode == "roper" && hasAction(m.Actions, "host-presence")
}

func (c *Controller) offerSeriesHost(revision uint64, s portal.SeriesView, m MatchView, previous *seriesRound) {
	if !seriesHostReady(m, "reserved") {
		return
	}
	if c.seriesHostOffers == nil {
		c.seriesHostOffers = make(map[string]seriesHostOffer)
	}
	c.seriesHostOffers[m.ID] = seriesHostOffer{revision: revision, expires: m.Expires, previous: previous,
		seriesRound: seriesRound{before: s, game: m.Game, host: m.Host, opponent: m.Opponent,
			role: m.Role, server: m.Server, room: m.Room}}
}

func (c *Controller) seriesHostCurrent(stored session.Session, offer seriesHostOffer, state string) bool {
	if !c.activeAccountRevision(stored, offer.revision) {
		return false
	}
	s := offer.before
	m, ok := c.openSeriesCard(stored.Player, s.Mode, s)
	if !ok || !offer.matches(m) || !seriesHostReady(m, state) || state == "reserved" && m.Expires != offer.expires {
		return false
	}
	if offer.previous != nil && !c.verifiedContinuation(*offer.previous, s, m) {
		return false
	}
	// An intervening series lookup can have invalidated the link.
	c.mu.RLock()
	defer c.mu.RUnlock()
	return s.MatchID == s.ID || c.seriesRounds[m.ID] == offer.seriesRound
}

func (c *Controller) refreshSeriesHostOffers(stored session.Session) {
	for id, offer := range c.seriesHostOffers {
		if !c.seriesHostCurrent(stored, offer, "reserved") {
			delete(c.seriesHostOffers, id)
			continue
		}
		offer.refreshed = true
		c.seriesHostOffers[id] = offer
	}
}

// ClaimSeriesHost consumes only this reservation, even if the response
// is lost. Retrying requires a new series list and a new Home check.
func (c *Controller) ClaimSeriesHost(id string, accountRevision uint64) Snapshot {
	if !c.beginAction("Host-Übernahme wird bestätigt …") {
		reply := c.Snapshot()
		reply.Error = "Es läuft bereits eine Portalaktion."
		return reply
	}
	fail := func(message string) Snapshot { return c.finish("Serie nicht bestätigt.", message) }
	stored, restored, signedIn := c.session()
	if !signedIn || !c.activeAccountRevision(stored, accountRevision) {
		return fail("Die Anmeldung hat sich geändert.")
	}
	offer, ok := c.seriesHostOffers[id]
	if !ok || offer.revision != accountRevision || !offer.refreshed ||
		!c.seriesHostCurrent(stored, offer, "reserved") {
		return fail("Die Runde hat sich geändert. Prüfe den Serienstand erneut.")
	}
	delete(c.seriesHostOffers, id)
	receipt, err := c.portal.ClaimHost(c.ctx, stored.Token, id)
	if unauthorized(err) {
		return c.finishExpired("Die Sitzung ist abgelaufen oder ungültig. Bitte melde dich erneut an.")
	}
	var api *portal.APIError
	if errors.As(err, &api) && api.Status >= 400 && api.Status < 500 {
		return fail(portalError(err))
	}
	const uncertain = "Die Fortsetzung ist nicht bestätigt. Prüfe die aktuellen Begegnungen."
	if err != nil || receipt.ID != id || receipt.Game != offer.game || receipt.Mode != offer.before.Mode ||
		!c.activeAccountRevision(stored, accountRevision) {
		return fail(uncertain)
	}
	_, err = c.accountHome(stored, restored)
	if unauthorized(err) {
		return c.finishExpired("Die Aktion wurde gesendet. Die Sitzung ist danach abgelaufen; bitte melde dich erneut an.")
	}
	if err != nil || !c.seriesHostCurrent(stored, offer, portal.StatePaired) {
		return fail(uncertain)
	}
	return c.finish("Host-Übernahme bestätigt.", "")
}
