package clientapp

import (
	"context"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

type seriesAPI interface {
	RoundSeries(context.Context, string, string, string) (*portal.SeriesView, error)
}

// Only a deliberate lookup of a previously verified round may query the
// league API. Never let this request reach the generic Community POST route.
func (c *Controller) roundSeries(q portal.CommunityRequest) CommunityReply {
	api, ok := c.portal.(seriesAPI)
	if !ok || !matchIDPattern.MatchString(q.ID) || (q.Mode != "bng" && q.Mode != "roper") {
		return CommunityReply{Error: "Für diese Runde ist kein Serienstand verfügbar."}
	}
	if !c.beginAction("Serienstand wird geprüft …") {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(text string) CommunityReply {
		c.finish("Serienstand nicht geladen.", text)
		return CommunityReply{Error: text}
	}
	stored, _, signedIn := c.session()
	if !signedIn {
		return fail("Melde dich zuerst an.")
	}
	verified := func() (uint64, bool) {
		c.mu.RLock()
		defer c.mu.RUnlock()
		if c.current == nil || *c.current != stored || !c.verifiedMatches[q.ID] {
			return 0, false
		}
		seen := false
		for _, m := range c.matches {
			if m.ID == q.ID {
				if seen || m.Mode != q.Mode {
					return 0, false
				}
				seen = true
			}
		}
		return c.accountRevision, seen
	}
	revision, own := verified()
	if !own {
		return fail("Aktualisiere deine Begegnungen, um diese Runde zu prüfen.")
	}
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	series, err := api.RoundSeries(ctx, stored.Token, q.Mode, q.ID)
	if unauthorized(err) {
		return CommunityReply{Error: c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.").Error}
	}
	if err != nil {
		return fail(communityError(q.Action, err))
	}
	if current, valid := verified(); !valid || current != revision {
		return fail("Die Anmeldung hat sich geändert.")
	}
	c.finish("Serienstand geprüft.", "")
	return CommunityReply{Data: portal.CommunityData{Action: q.Action, Series: series}}
}
