package clientapp

import (
	"context"
	"errors"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/session"
)

// GuestReview contains only what the Windows player actually saw. Neither
// an access token nor the identity or role of a participant comes from JS.
type GuestReview struct {
	AccountRevision uint64  `json:"accountRevision"`
	Game            string  `json:"game"`
	Winner          *string `json:"winner"`
	Seconds         *int    `json:"seconds"`
	PCWinner        *string `json:"pcWinner"`
	PCSeconds       *int    `json:"pcSeconds"`
}

func validGuestScore(winner *string, seconds *int) bool {
	return winner != nil && seconds != nil && *seconds >= 0 && *seconds <= 86400 &&
		(*winner == "pc" || *winner == "android" || *winner == "draw")
}

func (g GuestReview) matches(card MatchView) bool {
	return card.Game == g.Game && sameReportValue(card.Winner, g.Winner) &&
		sameReportValue(card.Seconds, g.Seconds) && sameReportValue(card.PCWinner, g.PCWinner) &&
		sameReportValue(card.PCSeconds, g.PCSeconds)
}

// ReviewGuest binds the explicit choice to the exact display, including
// when Home still shows a paired game or no longer lists this round.
func (c *Controller) ReviewGuest(id, action string, shown GuestReview) Snapshot {
	if (action != portal.DecisionConfirm && action != portal.DecisionDispute) ||
		shown.Game == "" || shown.AccountRevision == 0 || !validGuestScore(shown.Winner, shown.Seconds) ||
		((shown.PCWinner != nil || shown.PCSeconds != nil) && !validGuestScore(shown.PCWinner, shown.PCSeconds)) {
		return c.localActionError("Entscheidung wird vorbereitet …", reviewRefresh)
	}
	return c.decision(id, action, &shown, nil)
}

type checkedDecisionAPI interface {
	DecisionChecked(context.Context, string, string, string, string) (portal.Receipt, error)
}

var errGuestRefMissing = errors.New(reviewRefresh)

// Remember the requirement, never a reusable reference. A later read from
// an older portal instance must not downgrade this match to a blind write.
// This does not establish ownership or make a detail card part of Home.
func (c *Controller) requireGuestRefLocked(id string) {
	if c.guestRefRequired == nil {
		c.guestRefRequired = make(map[string]bool)
	}
	c.guestRefRequired[id] = true
}

func (c *Controller) rememberGuestRef(stored session.Session, m *portal.Match) {
	if m == nil || m.DecisionRef == "" || !matchIDPattern.MatchString(m.ID) ||
		!ownGuest(stored.Player, m.Role, m.Host, m.Opponent) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current != nil && *c.current == stored {
		c.requireGuestRefLocked(m.ID)
	}
}

// A fresh private card on an upgraded portal supplies its own precondition.
// Never retry a failed conditional write on the legacy path. A missing
// reference is only compatible with a card that never advertised one.
func (c *Controller) submitGuestDecision(ctx context.Context, stored session.Session, id, action, ref string) (portal.Receipt, error) {
	card, ok := c.guestCard(stored, id)
	if !ok || ctx.Err() != nil {
		return portal.Receipt{}, portal.ErrProtocol
	}
	if ref != "" {
		api, ok := c.portal.(checkedDecisionAPI)
		if !ok {
			return portal.Receipt{}, errGuestRefMissing
		}
		return api.DecisionChecked(ctx, stored.Token, id, action, ref)
	}
	c.mu.RLock()
	required := c.guestRefRequired[id]
	c.mu.RUnlock()
	if required || card.decisionRef != "" {
		return portal.Receipt{}, errGuestRefMissing
	}
	return c.portal.Decision(ctx, stored.Token, id, action)
}

func ownGuest(player, role, host, opponent string) bool {
	return role == portal.RoleGuest && host != "" && player != "" && strings.EqualFold(opponent, player) && !strings.EqualFold(host, player)
}

// A partial or malformed host report must not become a decision via a
// direct bridge call. The guest's clock and result are independent.
func (m MatchView) reviewable(action string) bool {
	return m.State == portal.StateReported && m.Game != "" && validGuestScore(m.Winner, m.Seconds) &&
		hasAction(m.Actions, action)
}

// Called under the command lock. A previous session's match ID, a match
// as host, or a duplicate row is never permission for a guest decision.
func (c *Controller) guestCard(stored session.Session, id string) (MatchView, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	card, ok := c.guestCardLocked(stored, id)
	if card == nil {
		return MatchView{}, ok
	}
	return *card, true
}

func (c *Controller) guestCardLocked(stored session.Session, id string) (*MatchView, bool) {
	if c.current == nil || *c.current != stored || c.awaitingHomeLocked() || c.pollPaused || c.sessionExpired || c.decisionChecks[id] {
		return nil, false
	}
	var card *MatchView
	for i := range c.matches {
		m := &c.matches[i]
		if m.ID != id {
			continue
		}
		if card != nil || !c.verifiedMatches[id] || !ownGuest(stored.Player, m.Role, m.Host, m.Opponent) {
			return nil, false
		}
		card = m
	}
	// An absent card needs a fresh, authenticated lookup. In particular,
	// verifiedMatches remembers IDs even after they leave the recent list.
	return card, true
}

// Compare each report with its own earlier version, never with the other
// player's clock. A guest may receive a second report during review.
func sameReportValue[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func (m MatchView) sameReports(other MatchView) bool {
	return sameReportValue(m.Winner, other.Winner) && sameReportValue(m.Seconds, other.Seconds) &&
		sameReportValue(m.PCWinner, other.PCWinner) && sameReportValue(m.PCSeconds, other.PCSeconds)
}

// Check the current permissions. An open card may already be decided by
// the same player on another device. Final states need no extra request.
func (c *Controller) guestReport(stored session.Session, id string, card MatchView) (MatchView, error) {
	if card.ID != "" && card.State != portal.StatePaired && card.State != "reserved" && card.State != portal.StateReported {
		return card, nil
	}
	api, ok := c.portal.(communityAPI)
	if !ok {
		// Older adapters can only act on a verified report from Home.
		if card.State == portal.StateReported {
			return card, nil
		}
		return MatchView{}, nil
	}
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	var m *portal.Match
	if card.Tournament && card.State == portal.StateReported {
		// A cup can need the full bracket and series on both sides after
		// every round. Read current permissions from the participant's
		// Home, leaving detail reads for the bracket and older matches.
		h, err := c.portal.Home(ctx, stored.Token)
		if err != nil {
			return MatchView{}, err
		}
		if h.Player != stored.Player {
			return MatchView{}, portal.ErrProtocol
		}
		for i := range h.Matches {
			if h.Matches[i].ID == id {
				if m != nil {
					return MatchView{}, portal.ErrProtocol
				}
				m = &h.Matches[i]
			}
		}
	} else {
		data, err := api.Community(ctx, stored.Token, portal.CommunityRequest{Action: "match", ID: id})
		if err != nil {
			return MatchView{}, err
		}
		m = data.Match
	}
	if m == nil || m.ID != id || !ownGuest(stored.Player, m.Role, m.Host, m.Opponent) ||
		card.ID != "" && (m.Game != card.Game || m.Mode != card.Mode || !strings.EqualFold(m.Host, card.Host) || m.Server != card.Server || m.Room != card.Room || m.Tournament != card.Tournament) {
		return MatchView{}, nil
	}
	c.rememberGuestRef(stored, m)
	return matchView(*m), nil
}

const (
	reviewRefresh      = "Aktualisiere die Begegnungen, bevor du erneut entscheidest."
	guestReportArrived = "Die Gastmeldung ist inzwischen eingetroffen. Prüfe beide Meldungen und entscheide erneut."
	reservationTaken   = "Der Gastgeber hat die Partie inzwischen übernommen. Die Begegnung bleibt bestehen."
	reviewChanged      = "Die Runde hat sich geändert. Bitte prüfe die Begegnung erneut."
)

// The detail view may be newer than Home or outside its recent list. Only
// take the scores from that view. Identity comes from the verified read.
func reviewBaseline(before, read MatchView, shown *GuestReview) MatchView {
	if shown == nil {
		if before.State == portal.StateReported {
			return before
		}
		return read
	}
	if shown.Game != read.Game {
		return MatchView{}
	}
	read.Winner, read.Seconds = shown.Winner, shown.Seconds
	read.PCWinner, read.PCSeconds = shown.PCWinner, shown.PCSeconds
	return read
}

func (m MatchView) sameGuestRound(other MatchView) bool {
	return m.ID != "" && m.ID == other.ID && m.Game != "" && m.Game == other.Game &&
		m.Mode == other.Mode && m.Server == other.Server && m.Room == other.Room && m.Tournament == other.Tournament &&
		m.Role == portal.RoleGuest && other.Role == portal.RoleGuest &&
		m.Opponent == other.Opponent && m.Host == other.Host
}

func (m MatchView) changedReviewNotice(before MatchView, action string) string {
	if !m.sameGuestRound(before) {
		return ""
	}
	if action == portal.DecisionCancel {
		if before.State == "reserved" && m.State == portal.StatePaired {
			return reservationTaken
		}
		return ""
	}
	if before.State != portal.StateReported || !m.reviewable(action) || m.sameReports(before) {
		return ""
	}
	if before.PCWinner == nil && before.PCSeconds == nil && validGuestScore(m.PCWinner, m.PCSeconds) &&
		sameReportValue(m.Winner, before.Winner) && sameReportValue(m.Seconds, before.Seconds) {
		return guestReportArrived
	}
	return reviewChanged
}

// Keep the reports visible but remove stale actions until the next
// verified Home, including an automatic refresh.
func (c *Controller) holdReview(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.decisionChecks == nil {
		c.decisionChecks = make(map[string]bool)
	}
	c.decisionChecks[id] = true
	for i := range c.matches {
		if c.matches[i].ID == id {
			c.matches[i].Actions = []string{}
			c.matches[i].ActionNeeded = false
			c.matches[i].ReviewNotice = reviewRefresh
		}
	}
}

// A newer decision or result invalidates the click. Refresh the entire
// account so that series links, offers and the card agree. Never replay.
func (c *Controller) changedReview(stored session.Session, restored bool, id, action string, before MatchView) Snapshot {
	if _, err := c.accountHome(stored, restored); err != nil {
		if unauthorized(err) {
			return c.finishExpired("Die Sitzung ist abgelaufen oder ungültig. Bitte melde dich erneut an.")
		}
		c.holdReview(id)
		return c.finish("Aktion nicht ausgeführt.", portalError(err))
	}
	c.mu.Lock()
	state := ""
	if card, ok := c.guestCardLocked(stored, id); ok && card != nil {
		state = card.State
		card.ReviewNotice = card.changedReviewNotice(before, action)
	}
	c.mu.Unlock()
	if state == "confirmed" && action == portal.DecisionConfirm {
		return c.finish("Runde bestätigt", "")
	}
	if state == "disputed" && action == portal.DecisionDispute {
		return c.finish("Widersprochen", "")
	}
	return c.finish("Übersicht aktualisiert.", "Aktion nicht ausgeführt.")
}
