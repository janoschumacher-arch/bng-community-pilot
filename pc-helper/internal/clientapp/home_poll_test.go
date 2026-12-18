package clientapp

import (
	"context"
	"testing"
	"time"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/report"
	"bngpilot/pc-helper/internal/session"
)

type restoredHome struct {
	Portal
	home portal.Home
}

func (p restoredHome) Home(context.Context, string) (portal.Home, error) {
	return p.home, nil
}

func TestFirstPollAfterOfflineRestoreStaysReadOnly(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	match := portal.Match{ID: id, Role: portal.RoleHost, Host: "Nora", Opponent: "Paul"}
	entry := report.Entry{MatchID: id, Account: match.Host, Portal: portal.DefaultPortal, State: report.Pending}
	c := &Controller{
		ctx:           context.Background(),
		portalAddress: entry.Portal,
		portal:        restoredHome{home: portal.Home{Player: match.Host, Matches: []portal.Match{match}}},
		current:       &session.Session{Player: match.Host, Token: "mock"},
		restored:      true,
		reports:       map[string]report.Entry{id: entry},
	}
	// No delivery worker runs here. Even a transient enqueue stays observable.
	c.runtime.enabled = true
	c.runtime.reportQueued = make(map[string]time.Time)
	c.PollHome(c.revision)
	if !c.belongsToSessionLocked(entry) {
		t.Fatal("the restored match must be verified and eligible for explicit retry")
	}
	if len(c.runtime.reportQueued) != 0 {
		t.Fatal("reading Home after an offline restore scheduled a report")
	}
}
