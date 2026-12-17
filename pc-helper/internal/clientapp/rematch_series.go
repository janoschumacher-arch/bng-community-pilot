package clientapp

import (
	"context"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/session"
)

type openSeriesAPI interface {
	OpenRoundSeries(context.Context, string, string) ([]portal.SeriesView, error)
}

// Rematch already owns the foreground command. Check the personal list once,
// before reserving anything, without entering the Community action again.
func (c *Controller) rematchSeriesStatus(stored session.Session, oldID string, req portal.MatchRequest, requireLeague bool) (string, error) {
	api, ok := c.portal.(openSeriesAPI)
	if !ok {
		if requireLeague {
			return "", errNoLinkedRematch
		}
		return "", nil
	}
	revision, own := c.VerifiedMatchRevision(stored.Player, oldID)
	if !own {
		return "", portal.ErrProtocol
	}
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	open, err := api.OpenRoundSeries(ctx, stored.Token, req.Mode)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if now, valid := c.VerifiedMatchRevision(stored.Player, oldID); !valid || now != revision {
		return "", portal.ErrProtocol
	}
	if requireLeague && open == nil {
		// The league list returns nil for a 404 and a non-nil empty
		// slice when the authenticated player has no open series.
		return "", errNoLinkedRematch
	}
	if len(open) == 0 {
		return "", nil
	}
	// Later confirmed rounds are absent from the series response. Compare
	// both aliases with the authenticated Home, including disputed and
	// cancelled rounds. A matching pair alone never proves a specific series.
	byID := make(map[string]MatchView)
	for _, m := range c.Snapshot().Matches {
		byID[m.ID] = m
	}
	other := false
	for _, s := range open {
		if s.ID == oldID || s.MatchID == oldID {
			switch {
			case s.State == "review":
				return "Die Serie wird geprüft. Warte vor einer Revanche auf die Entscheidung.", nil
			case s.Paused:
				return "Die Serie ist pausiert. Setze sie im Portal fort, bevor du eine Revanche anfragst.", nil
			default:
				return "Die Serie läuft noch. Öffne die nächste Runde unter „Begegnungen“.", nil
			}
		}
		if s.BestOf == 1 && !s.Paused && s.State == "open" {
			continue // Ordinary invitations keep the existing selection flow.
		}
		for _, id := range []string{s.MatchID, s.ID} {
			m, exists := byID[id]
			if !exists || m.Tournament || m.Mode != req.Mode || m.Server != req.Server || m.Room != req.Room {
				continue
			}
			if m.Role == portal.RoleHost && strings.EqualFold(m.Opponent, req.Opponent) ||
				m.Role == portal.RoleGuest && strings.EqualFold(m.Host, req.Opponent) {
				other = true
			}
		}
	}
	if other {
		return "Mit diesem Gegner ist noch eine Serie offen. Prüfe unter „Begegnungen“ den Serienstand und die nächste Runde.", nil
	}
	return "", nil
}
