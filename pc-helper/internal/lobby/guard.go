package lobby

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"time"
)

const (
	errCooling         refusal = "Verbindungspause. Bitte warte vor dem nächsten Versuch."
	maxStartsPerMinute         = 6
	maxStartsPerHour           = 16
	stableWindow               = 3 * time.Minute
	maxListGap                 = 100 * time.Second
	minListInterval            = 3 * time.Second
)

// GuardStatus is the entire diagnostic record. It lives only in the current
// client and contains no player, room, message, network address or raw error.
type GuardStatus struct {
	RetryAt  int64  `json:"retryAt"` // Unix milliseconds, presentation only
	Failures int    `json:"failures"`
	Code     string `json:"code"`
}

// Per server, not per socket. Otherwise a single successful login or a
// server switch would punch a hole through the retry limit.
type loginGuard struct {
	starts   [maxStartsPerHour]time.Time
	until    time.Time
	failures int
	code     string
}

func serverIndex(server string) int {
	if server == Networks333 {
		return 1
	}
	return 0 // ConnectNation validates the server before creating an actor.
}

func (s *session) guard() *loginGuard {
	return &s.client.guards[serverIndex(s.state.Server)]
}

func (g *loginGuard) limitUntil() time.Time {
	// Oldest timestamp in each rolling window. Zero slots are in the past.
	hour := g.starts[0].Add(time.Hour)
	minute := g.starts[len(g.starts)-maxStartsPerMinute].Add(time.Minute)
	if minute.After(hour) {
		return minute
	}
	return hour
}

func (g *loginGuard) atLimit(now time.Time) bool {
	return now.Before(g.limitUntil())
}

func (g *loginGuard) admit(now time.Time) bool {
	if now.Before(g.until) || g.atLimit(now) {
		return false
	}
	copy(g.starts[:], g.starts[1:])
	g.starts[len(g.starts)-1] = now
	return true
}

func (c *Client) guardView() map[string]GuardStatus {
	now := c.times.now()
	var view map[string]GuardStatus
	for i, server := range [...]string{FragNet, Networks333} {
		g := &c.guards[i]
		until, code := g.until, g.code
		if limit := g.limitUntil(); limit.After(until) && limit.After(now) {
			until, code = limit, "limit"
		}
		if !until.After(now) && g.failures == 0 {
			continue
		}
		if view == nil {
			view = make(map[string]GuardStatus, 2)
		}
		state := GuardStatus{Failures: g.failures, Code: code}
		if until.After(now) {
			// Round up so the button cannot unlock a fraction too early.
			state.RetryAt = until.Add(time.Millisecond - time.Nanosecond).UnixMilli()
		}
		view[server] = state
	}
	return view
}

func failureCode(err error) string {
	var rejected refusal
	var dns *net.DNSError
	var network net.Error
	switch {
	case errors.Is(err, nameTaken):
		return "name_busy"
	case errors.As(err, &rejected):
		return "refused"
	case errors.Is(err, errProtocol):
		return "protocol"
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &network) && network.Timeout()):
		return "timeout"
	case errors.As(err, &dns):
		return "dns"
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return "eof"
	default:
		return "connection"
	}
}

func (s *session) noteFailure(err error) time.Duration {
	g := s.guard()
	g.failures++
	g.code = failureCode(err)
	// The same progression as the watchdog, with independent random jitter.
	base := min(5*time.Minute, s.client.times.retryDelay<<min(g.failures-1, 5))
	delay := base + rand.N(max(time.Nanosecond, base/5))
	g.until = s.client.times.now().Add(delay)
	return delay
}

// Only a complete refresh counts, never a chat notification or an ACK.
// A fresh socket starts a new stability period even after a brief success.
func (s *session) noteLists() {
	now := s.client.times.now()
	if s.lastList.IsZero() || now.Sub(s.lastList) > maxListGap {
		s.stableSince = now
	}
	s.lastList = now
	if now.Sub(s.stableSince) >= stableWindow {
		g := s.guard()
		g.failures, g.until, g.code = 0, time.Time{}, ""
		// Keep the rolling login budget even when the connection recovers.
		s.retries, s.recovering = 0, false
	}
}

func (s *session) autoRefreshDue() bool {
	// A heartbeat after suspend and the checks before a write must never
	// wait behind the coalescing window for incoming roster changes.
	return s.overdue() || (s.dirty && (s.lastAuto.IsZero() || s.client.times.now().Sub(s.lastAuto) >= minListInterval))
}
