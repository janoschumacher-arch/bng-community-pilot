package clientapp

import (
	"context"
	"errors"
	"net/http"
	"time"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/session"
)

// DetailReply belongs only to the requesting view. An empty reply leaves it
// untouched. Review asks for a foreground read of a legacy report.
// Unavailable withdraws a bracket the portal no longer allows us to show.
type DetailReply struct {
	Data        *portal.CommunityData `json:"data,omitempty"`
	RetryAfter  int                   `json:"retryAfter,omitempty"`
	Review      bool                  `json:"review,omitempty"`
	Unavailable bool                  `json:"unavailable,omitempty"`
}

// PollDetail shares the cancellable slot with PollHome, but has a separate
// rate limit across all detail IDs and accounts. Never start a command, load
// Home, change session state or enqueue a report from this path.
func (c *Controller) PollDetail(revision uint64, action, id string) DetailReply {
	req := portal.CommunityRequest{Action: action, ID: id}
	api, ok := c.portal.(communityAPI)
	if !ok || (action != "match" && action != "tournament") || !req.Valid() {
		return DetailReply{}
	}

	c.runtime.mu.Lock()
	c.mu.Lock()
	stored, allowed := c.detailSessionLocked(revision, req)
	if !allowed || c.pollCancel != nil || time.Now().Before(c.detailPollAfter) {
		c.mu.Unlock()
		c.runtime.mu.Unlock()
		return DetailReply{}
	}
	account := c.accountRevision
	ctx, cancel := context.WithTimeout(c.ctx, 4*time.Second)
	c.pollCancel = cancel
	c.detailPollAfter = time.Now().Add(homePollInterval)
	c.mu.Unlock()
	c.runtime.mu.Unlock()
	defer cancel()

	data, err := api.Community(ctx, stored.Token, req)
	reply := DetailReply{}
	requireRef := false
	if err == nil && ctx.Err() == nil && data.Action == action && data.Version == 1 && data.Code == "" {
		// Project only the requested object, even if a portal sends extra fields.
		switch action {
		case "match":
			if m := data.Match; m != nil && m.ID == id && m.Self() == stored.Player {
				requireRef = m.DecisionRef != "" && ownGuest(stored.Player, m.Role, m.Host, m.Opponent)
				// The same local, read-only check as the foreground details.
				// Only an explicit foreground read can offer an assignment.
				if assignment, _ := c.assignmentFor(stored.Player, data); assignment != nil {
					reply.Review = true
				} else {
					reply.Data = &portal.CommunityData{Version: 1, Action: action, Match: m,
						TournamentID: data.TournamentID, Manual: data.Manual, CanEnd: data.CanEnd}
				}
			}
		case "tournament":
			if t := data.Tournament; t != nil && t.ID == id {
				restrictPairings(t, stored.Player)
				reply.Data = &portal.CommunityData{Version: 1, Action: action, Tournament: t}
			}
		}
	}

	c.runtime.mu.Lock()
	defer c.runtime.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pollCancel = nil
	current, allowed := c.detailSessionLocked(revision, req)
	if ctx.Err() != nil || !allowed || current != stored || c.accountRevision != account {
		return DetailReply{}
	}
	if requireRef {
		c.requireGuestRefLocked(id)
	}
	var failure *portal.APIError
	if !errors.As(err, &failure) {
		return reply
	}
	if action == "tournament" && (failure.Status == http.StatusForbidden || failure.Status == http.StatusNotFound) {
		return DetailReply{Unavailable: true}
	}
	if failure.Status == http.StatusTooManyRequests {
		wait := failure.RetryAfter
		if wait <= 0 {
			wait = time.Minute
		}
		wait = max(wait, homePollInterval)
		c.detailPollAfter = time.Now().Add(wait)
		reply.RetryAfter = waitSeconds(wait)
	}
	return reply
}

// Bracket permissions and private links come from different roles. Apply
// the same limits on a foreground read and a background refresh.
func restrictPairings(t *portal.Tournament, player string) {
	if t == nil {
		return
	}
	for i := range t.Pairs {
		p := &t.Pairs[i]
		if player == "" || t.Organizer != player {
			p.Decide, p.Reopen = false, false
		}
		if !p.Decide {
			p.DecisionRef = ""
		}
		if player == "" || player != p.Guest && player != p.Host {
			p.MatchID = ""
		}
	}
}

// Both runtime.mu and mu are held. An unverified login must never fall back
// to the public version of the same bracket.
func (c *Controller) detailSessionLocked(revision uint64, req portal.CommunityRequest) (session.Session, bool) {
	if !c.pollIdleLocked(revision) || c.sessionExpired {
		return session.Session{}, false
	}
	if c.current == nil {
		return session.Session{}, req.Public()
	}
	return *c.current, c.current.Player != "" && c.current.Token != "" &&
		(!c.restored || c.verifiedMatches != nil)
}
