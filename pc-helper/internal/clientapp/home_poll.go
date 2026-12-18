package clientapp

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

const homePollInterval = 20 * time.Second

func waitSeconds(d time.Duration) int {
	return int((d-1)/time.Second + 1)
}

// PollHome is read-only, including the first verification after offline restore.
// A foreground command cancels the request and always wins.
// The return value is a minimum delay in seconds, zero means normal cadence.
func (c *Controller) PollHome(revision uint64) int {
	c.runtime.mu.Lock()
	c.mu.Lock()
	if c.pollCancel != nil || !c.mayPollLocked(revision) || time.Now().Before(c.pollAfter) {
		c.mu.Unlock()
		c.runtime.mu.Unlock()
		return 0
	}
	stored := *c.current
	ctx, cancel := context.WithTimeout(c.ctx, 4*time.Second)
	c.pollCancel = cancel
	c.pollAfter = time.Now().Add(homePollInterval)
	c.mu.Unlock()
	c.runtime.mu.Unlock()
	defer cancel()

	// Do not acquire commands or presenceCall across I/O. A poll must not
	// delay a manual refresh, heartbeat, account change or the start of a game.
	home, err := c.portal.Home(ctx, stored.Token)
	c.runtime.mu.Lock()
	c.mu.Lock()
	c.pollCancel = nil
	current := ctx.Err() == nil && c.mayPollLocked(revision) && c.current.Token == stored.Token &&
		c.current.Player == stored.Player
	changed, delay := false, 0
	if current {
		var api *portal.APIError
		switch {
		case unauthorized(err):
			// Leave credentials and any running observers to the foreground flow.
			c.pollPaused = true
			changed = true
			if c.failure == "" {
				c.failure = "Die Portalsitzung muss geprüft werden. Wähle Aktualisieren."
			}
		case errors.As(err, &api) && api.Status == http.StatusTooManyRequests && api.RetryAfter > 0:
			c.pollAfter = time.Now().Add(api.RetryAfter)
			delay = waitSeconds(api.RetryAfter)
		case err == nil && home.Player == stored.Player:
			matches, opponents, own, seeking, hosts := homeLists(home)
			before := c.accountRevision
			unverified := c.restored && c.verifiedMatches == nil
			c.recordMatchesLocked(matches)
			changed = unverified || before != c.accountRevision
			// A later command can have failed with the same network error.
			// Clear only the notice left by the initial offline restore.
			if unverified && c.status == restorePendingStatus {
				c.status, c.failure = restoreSuccessStatus, ""
			}
			if !reflect.DeepEqual(c.matches, matches) || !slices.Equal(c.opponents, opponents) ||
				c.ownSeekRevision != home.OwnSeekRevision || !reflect.DeepEqual(c.ownSeek, own) ||
				!slices.Equal(c.seeking, seeking) || !slices.Equal(c.hosts, hosts) {
				c.matches, c.opponents, c.seeking, c.hosts = matches, opponents, seeking, hosts
				c.setOwnSeekLocked(own, home.OwnSeekRevision)
				changed = true
			}
		}
	}
	if changed {
		c.revision++
	}
	c.mu.Unlock()
	c.runtime.mu.Unlock()
	if changed {
		c.publish()
	}
	return delay
}

// Both runtime.mu and mu are held, in the same order as observation startup.
func (c *Controller) mayPollLocked(revision uint64) bool {
	return c.ctx.Err() == nil && !c.pollPaused && !c.busy && revision == c.revision &&
		c.current != nil && c.current.Token != "" && c.runtime.observation == nil &&
		c.runtime.presence == nil && c.runtime.networkPair == ""
}
