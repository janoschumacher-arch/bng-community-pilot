package clientapp

import (
	"time"

	"bngpilot/pc-helper/internal/portal"
)

// A rated rematch keeps the same two roles across rounds. An Android
// pairing belongs to one BnG round and never grants a PC host claim.
func continuationRole(s portal.SeriesView, m MatchView) bool {
	return (s.Kind == "regular" || s.Kind == "rematch" && s.Rated) &&
		(!m.AppPaired || m.Mode == "bng" && m.Role == portal.RoleGuest)
}

// An initial game starts at zero. A later game needs the exact series and
// score recorded while it was still active. Never infer a missing link
// from the players or the order of cards in Home.
func (c *Controller) offerContinuation(player string, revision uint64, source MatchView, prior seriesRound, s portal.SeriesView) bool {
	if !continuationRole(s, source) || s.State != "open" || s.BestOf != 3 || s.Paused || s.Mode != source.Mode ||
		source.Game == "" || source.Tournament {
		return false
	}
	if s.ID == source.ID {
		if prior != (seriesRound{}) {
			return false
		}
		start := s
		start.MatchID, start.HostWins, start.GuestWins, start.Draws = s.ID, 0, 0, 0
		prior = seriesRound{before: start, game: source.Game, host: source.Host, opponent: source.Opponent,
			role: source.Role, server: source.Server, room: source.Room}
	}
	if !prior.follows(source, &s) {
		return false
	}
	next, ok := c.openSeriesCard(player, source.Mode, s)
	if !ok || !c.verifiedContinuation(prior, s, next) {
		return false
	}
	if next.Role == portal.RoleHost && next.State == "reserved" {
		c.offerSeriesHost(revision, s, next, &prior)
	}
	return true
}

// Recheck both sides of the transition on the explicit Refresh and again
// when claiming. The preceding result may have disappeared or changed.
func (c *Controller) verifiedContinuation(prior seriesRound, s portal.SeriesView, next MatchView) bool {
	until, err := time.Parse(time.RFC3339Nano, next.Expires)
	if err != nil || !until.After(time.Now()) || !continuationRole(s, next) ||
		next.Game == prior.game || next.Winner != nil || next.Seconds != nil || next.PCWinner != nil || next.PCSeconds != nil ||
		next.Role != prior.role || next.Host != prior.host || next.Opponent != prior.opponent ||
		next.Server != prior.server || next.Room != prior.room {
		return false
	}
	switch next.State {
	case "reserved":
		if next.AppPaired || next.HostState != "" || next.HostUntil != "" || len(next.Actions) != 1 ||
			next.Role == portal.RoleHost && !hasAction(next.Actions, "claim-host") ||
			next.Role == portal.RoleGuest && !hasAction(next.Actions, "cancel") {
			return false
		}
	case portal.StatePaired:
		if next.HostState != "" || next.HostUntil != "" {
			end, err := time.Parse(time.RFC3339Nano, next.HostUntil)
			if next.HostState != portal.PresenceWaiting || err != nil || !end.After(time.Now()) {
				return false
			}
		}
		for _, action := range next.Actions {
			if !(action == "observe" && next.Mode == "bng" || action == "host-presence" && next.Role == portal.RoleHost ||
				action == "cancel" && next.Role == portal.RoleGuest) {
				return false
			}
		}
		if next.Mode == "bng" && !hasAction(next.Actions, "observe") ||
			next.Mode == "roper" && (next.Role == portal.RoleHost && !hasAction(next.Actions, "host-presence") ||
				next.Role == portal.RoleGuest && !hasAction(next.Actions, "cancel")) {
			return false
		}
	default:
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	id := prior.before.MatchID
	link, linked := c.seriesRounds[id]
	if !c.verifiedMatches[id] || (id != s.ID) != linked || linked && link != prior {
		return false
	}
	current := c.seriesRounds[next.ID]
	if current.conflict || current.before != s || !current.matches(next) {
		return false
	}
	for _, m := range c.matches {
		if m.ID == id {
			if !continuationRole(s, m) || !prior.follows(m, &s) {
				return false
			}
			// Check the exact Home rights on either side of a rematch or
			// Android pairing. Regular PC games keep their legacy checks.
			if next.State == portal.StatePaired && (m.AppPaired || next.AppPaired || s.Kind == "rematch") {
				right := "cancel"
				if next.Role == portal.RoleHost {
					right = "host-presence"
				}
				if next.Mode == "roper" {
					return len(next.Actions) == 1 && next.Actions[0] == right
				}
				return len(next.Actions) == 2 && hasAction(next.Actions, "observe") && hasAction(next.Actions, right)
			}
			return true
		}
	}
	return false
}
