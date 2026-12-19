package clientapp

import "bngpilot/pc-helper/internal/portal"

// The league lists only the series ID and its current round ID. Keep their
// exact association while that round is also present in authenticated Home.
// Never infer it from a score, the order of the matches or a player's name.
type seriesRound struct {
	before                                   portal.SeriesView
	game, host, opponent, role, server, room string
	conflict                                 bool
}

func (r seriesRound) matches(m MatchView) bool {
	return !m.Tournament && r.before.MatchID == m.ID && r.before.Mode == m.Mode &&
		r.game == m.Game && r.host == m.Host && r.opponent == m.Opponent &&
		r.role == m.Role && r.server == m.Server && r.room == m.Room
}

// A second, incompatible association for the same game must not replace
// the first one. Keep the conflict until the card or account is cleared.
func (c *Controller) rememberSeriesRound(revision uint64, source MatchView, s *portal.SeriesView) (conflict bool) {
	if s == nil || s.State != "open" || s.Paused || s.BestOf != 3 || s.Kind == "cup" ||
		s.ID == s.MatchID || !matchIDPattern.MatchString(s.ID) || !matchIDPattern.MatchString(s.MatchID) ||
		source.Tournament || source.Mode != s.Mode {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current == nil || c.accountRevision != revision || c.sessionExpired || c.pollPaused ||
		!c.verifiedMatches[source.ID] || !c.verifiedMatches[s.MatchID] {
		return false
	}
	for _, m := range c.matches {
		if m.ID != s.MatchID || (m.State != "reserved" && m.State != "paired" && m.State != "reported") {
			continue
		}
		link := seriesRound{before: *s, game: m.Game, host: source.Host, opponent: source.Opponent,
			role: source.Role, server: source.Server, room: source.Room}
		if !link.matches(m) {
			return false
		}
		if c.seriesRounds == nil {
			c.seriesRounds = make(map[string]seriesRound)
		}
		if prior, exists := c.seriesRounds[m.ID]; exists && prior != link {
			prior.conflict = true
			c.seriesRounds[m.ID] = prior
			return true
		}
		c.seriesRounds[m.ID] = link
		return false
	}
	return false
}

// The boolean authorizes a lookup of the next round. A deciding result
// may prove the final score but can never by itself authorize a rematch.
func (r seriesRound) after(m MatchView) (portal.SeriesView, bool) {
	s := r.before
	if r.conflict || !r.matches(m) || m.State != "confirmed" || m.Winner == nil {
		return s, false
	}
	switch *m.Winner {
	case "android":
		s.HostWins++
	case "pc":
		s.GuestWins++
	case "draw":
		s.Draws++
	default:
		return s, false
	}
	if s.HostWins == 2 || s.GuestWins == 2 {
		s.State = "done"
		return s, false
	}
	return s, true
}

func (r seriesRound) follows(m MatchView, fresh *portal.SeriesView) bool {
	expected, ok := r.after(m)
	if !ok || fresh == nil || fresh.MatchID == m.ID || fresh.MatchID == expected.ID ||
		!matchIDPattern.MatchString(fresh.MatchID) || (fresh.State != "open" && fresh.State != "review") {
		return false
	}
	expected.MatchID, expected.State, expected.Paused = fresh.MatchID, fresh.State, fresh.Paused
	return expected == *fresh
}
