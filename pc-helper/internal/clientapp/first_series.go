package clientapp

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/session"
)

type firstSeriesAPI interface {
	openSeriesAPI
	CreateBestOfThree(context.Context, string, portal.MatchRequest, []portal.Seek) (portal.MatchCreated, error)
}

type friendlySeriesAPI interface {
	openSeriesAPI
	CreateFriendly(context.Context, string, portal.MatchRequest, []portal.Seek, int) (portal.MatchCreated, error)
}

const changedInvitationAccount = "Die Anmeldung hat sich geändert. Aktualisiere die Begegnungen vor der Einladung."

var errNoFirstSeries = errors.New("Dieses Portal unterstützt keine überprüfbare Best-of-3-Einladung.")

// The name must resolve to exactly one opponent in the latest authenticated
// Home. A public profile alone is never authority to invite someone.
func seriesOpponent(h portal.Home, wanted string) (string, bool) {
	if strings.EqualFold(h.Player, wanted) {
		return "", false
	}
	var canonical string
	for _, name := range h.Opponents {
		if !strings.EqualFold(name, wanted) {
			continue
		}
		if canonical != "" || !inviteName.MatchString(name) {
			return "", false
		}
		canonical = name
	}
	return canonical, canonical != ""
}

// A receipt can leave the recent list or turn up under a different role.
// Only a unique, closed round with the original pairing releases the marker.
func (i invitation) closedSeriesRound(player string, matches []MatchView) bool {
	found := false
	for _, m := range matches {
		if m.ID != i.Expected {
			continue
		}
		if found || m.Tournament || m.Role != portal.RoleGuest || !strings.EqualFold(m.Opponent, player) ||
			!strings.EqualFold(m.Host, i.Request.Opponent) || m.Mode != i.Request.Mode ||
			m.Server != i.Request.Server || m.Room != i.Request.Room ||
			(m.State != "confirmed" && m.State != "cancelled" && m.State != "expired") {
			return false
		}
		found = true
	}
	return found
}

func (c *Controller) activeAccountRevision(stored session.Session, revision uint64) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return revision != 0 && revision == c.accountRevision && c.current != nil && *c.current == stored &&
		!c.sessionExpired && !c.pollPaused && c.ctx.Err() == nil
}

func (c *Controller) reserveFirstSeries(stored session.Session, revision uint64, task invitation, seeking []portal.Seek) (portal.MatchCreated, error) {
	unsent := func(err error) (portal.MatchCreated, error) {
		return portal.MatchCreated{}, errors.Join(portal.ErrFirstSeriesNotSent, err)
	}
	regular, _ := c.portal.(firstSeriesAPI)
	friendly, _ := c.portal.(friendlySeriesAPI)
	var api openSeriesAPI = regular
	if task.Friendly {
		api = friendly
	}
	if api == nil {
		return unsent(errNoFirstSeries)
	}
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	defer cancel()
	list, err := api.OpenRoundSeries(ctx, stored.Token, task.Request.Mode)
	if err != nil {
		return unsent(err)
	}
	if list == nil {
		return unsent(errNoFirstSeries)
	}
	if !c.activeAccountRevision(stored, revision) {
		return unsent(portal.ErrProtocol)
	}
	if task.Friendly {
		return friendly.CreateFriendly(ctx, stored.Token, task.Request, seeking, task.BestOf)
	}
	return regular.CreateBestOfThree(ctx, stored.Token, task.Request, seeking)
}

func firstSeriesError(err error, friendly bool) string {
	var api *portal.APIError
	switch {
	case errors.Is(err, portal.ErrFirstSeriesUnavailable):
		if friendly {
			return "Das Portal hat dieses Freundschaftsspiel nicht freigegeben. Prüfe die offenen Serien."
		}
		return "Das Portal hat diese Paarung nicht freigegeben. Prüfe offene Serien, Pflichtduelle und Paarlimit."
	case errors.Is(err, errNoFirstSeries), errors.As(err, &api) && api.Status == http.StatusNotFound:
		if friendly {
			return "Dieses Portal unterstützt keine überprüfbare Einladung zum Freundschaftsspiel."
		}
		return errNoFirstSeries.Error()
	case errors.Is(err, portal.ErrProtocol):
		return "Das Portal konnte Gegner oder Serienformat nicht eindeutig bestätigen. Es wurde nichts gesendet."
	default:
		return portalError(err)
	}
}

// A matching pair in Home could also be a single game, a later round, or
// a separate rematch. Only a verified first round can become a shortcut.
// This is always a read, including after a disconnect or a restart.
func (c *Controller) verifyFirstSeries(stored session.Session, entries []invitation, idx int, view InvitationView, created bool) Snapshot {
	pending := "Best-of-3 noch nicht geprüft."
	if view.Friendly {
		pending = "Freundschaftsspiel noch nicht geprüft."
	}
	// If an explicit recheck fails, hide the shortcut while retaining
	// the receipt and the duplicate guard. A stale proof must never make
	// an unverified round appear to have the requested format.
	if entries[idx].Verified {
		entries = slices.Clone(entries)
		entries[idx].Verified = false
		if !c.pinInvitations(stored.Player, entries) {
			return c.finish(pending, "Die Zuordnung konnte nicht gespeichert werden. Prüfe die Begegnungen.")
		}
	}
	unresolved := func() Snapshot {
		if view.Friendly {
			return c.finish("Format ungeklärt.", "Das Portal hat die Einladung noch nicht als Freundschaftsspiel ohne Wertung bestätigt. Prüfe die Begegnungen. Kein erneuter Versand.")
		}
		return c.finish("Format ungeklärt.", "Die Einladung ist noch nicht als Best-of-3 bestätigt. Prüfe die Begegnungen. Kein erneuter Versand.")
	}
	api, ok := c.portal.(openSeriesAPI)
	revision, own := c.VerifiedMatchRevision(stored.Player, view.MatchID)
	if !ok || !own || !c.activeAccountRevision(stored, revision) {
		return unresolved()
	}
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	list, err := api.OpenRoundSeries(ctx, stored.Token, view.Mode)
	if unauthorized(err) {
		return c.finishExpired("Die Sitzung ist nach dem Versand abgelaufen. Prüfe die Begegnungen nach der Anmeldung.")
	}
	if err != nil {
		return c.finish(pending, portalError(err))
	}
	if ctx.Err() != nil || !c.activeAccountRevision(stored, revision) {
		return unresolved()
	}
	kind, rated := "regular", true
	if view.Friendly {
		kind, rated = "friendly", false
	}
	verified := false
	for _, s := range list {
		if s.ID != view.MatchID && s.MatchID != view.MatchID {
			continue
		}
		if verified || s.ID != view.MatchID || s.MatchID != view.MatchID || s.Mode != view.Mode ||
			s.State != "open" || s.Kind != kind || s.BestOf != view.BestOf || s.Rated != rated || s.Paused ||
			s.GuestWins != 0 || s.HostWins != 0 || s.Draws != 0 {
			return unresolved()
		}
		verified = true
	}
	if !verified {
		return unresolved()
	}
	// Retain the proven ID until the invitation is no longer open. The
	// legacy path then cannot issue a second invitation for the same key.
	entries = slices.Clone(entries)
	entries[idx].Expected = view.MatchID
	entries[idx].Verified = true
	if !c.pinInvitations(stored.Player, entries) {
		found := "Best-of-3 gefunden."
		if view.Friendly {
			found = "Freundschaftsspiel gefunden."
		}
		return c.finish(found, "Die Zuordnung konnte nicht gespeichert werden. Prüfe die Begegnungen.")
	}
	if view.Friendly {
		if created {
			return c.finish("Freundschaftsspiel erstellt. Übersicht aktualisiert.", "")
		}
		return c.finish("Passendes Freundschaftsspiel gefunden. Prüfe die Begegnung. Kein erneuter Versand.", "")
	}
	if created {
		return c.finish("Best-of-3 erstellt. Übersicht aktualisiert.", "")
	}
	return c.finish("Passendes Best-of-3 gefunden. Prüfe die Begegnung. Kein erneuter Versand.", "")
}
