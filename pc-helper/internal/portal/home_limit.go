package portal

import (
	"sync"
	"time"
)

// Home is rate limited by portal address, including across account changes.
// Never hold up a start check by sleeping or throttle independent report calls.
type homeLimit struct {
	mu       sync.Mutex
	until    time.Time
	fallback time.Duration
}

func (l *homeLimit) remaining(now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return max(0, l.until.Sub(now))
}

func (l *homeLimit) limited(now time.Time, wait time.Duration) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if wait <= 0 {
		l.fallback = min(2*time.Minute, max(10*time.Second, l.fallback*2))
		wait = l.fallback
	}
	if next := now.Add(wait); next.After(l.until) {
		l.until = next
	}
	return l.until.Sub(now)
}

func (l *homeLimit) success(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// A successful concurrent request cannot shorten an outstanding limit.
	if !l.until.After(now) {
		l.fallback = 0
	}
}
