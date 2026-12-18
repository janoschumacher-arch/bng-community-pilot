package clientapp

import (
	"context"
	"errors"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/watch"
)

// ReserveLobby shares the classic launch interlock. It remains held across
// reconnects and is released only after the TCP session has been closed.
func (c *Controller) ReserveLobby() error {
	c.runtime.transition.Lock()
	defer c.runtime.transition.Unlock()
	if !c.runtime.enabled {
		return errors.New("Der gemeinsame Zustandsordner fehlt.")
	}
	if c.runtime.lobbyOpen {
		return nil
	}
	if c.runtime.wrapperDone != nil {
		select {
		case <-c.runtime.wrapperDone:
			c.runtime.wrapperDone = nil
		default:
			return errors.New("Schließe das klassische Menü vor der Anmeldung.")
		}
	}
	c.runtime.mu.Lock()
	occupied := c.runtime.observation != nil || c.runtime.presence != nil
	c.runtime.mu.Unlock()
	if occupied {
		return errors.New("Beende zuerst die aktuelle Beobachtung oder Hostmeldung.")
	}
	c.runtime.lobbyOpen = true
	return nil
}

func (c *Controller) ReleaseLobby() {
	c.runtime.transition.Lock()
	c.runtime.lobbyOpen = false
	c.NetworkPaired("")
	c.runtime.transition.Unlock()
}

// Reserve an unused report ID in the same critical section that excludes
// manual reporting and assignment. Roper guests have no local observer.
// An empty ID releases the setup on discard or completion.
func (c *Controller) NetworkPaired(matchID string) error {
	if matchID != "" {
		if !c.runtime.handoff.TryLock() {
			return errReportSlot
		}
		defer c.runtime.handoff.Unlock()
	}
	c.runtime.mu.Lock()
	defer c.runtime.mu.Unlock()
	if matchID != "" && !c.reportSlotAvailableLocked(matchID, "", true) {
		return errReportSlot
	}
	c.runtime.networkPair = matchID
	return nil
}

// The final process creation can follow CheckNetworkStart by several
// seconds. Free games have neither a networkPair nor a result watcher.
func (c *Controller) BeginNetworkLaunch() (release func(), err error) {
	if !c.runtime.handoff.TryLock() {
		return nil, errors.New("Es läuft bereits eine Portalaktion.")
	}
	return c.runtime.handoff.Unlock, nil
}

// NetworkObserving keeps staged files alive even when the session expires
// and the public snapshot must conceal the match ID. If exit verification
// failed, file access has ended but CheckNetworkStart still blocks a restart.
func (c *Controller) NetworkObserving(matchID string) bool {
	c.runtime.mu.Lock()
	defer c.runtime.mu.Unlock()
	o := c.runtime.observation
	return o != nil && o.integrated && o.match.ID == matchID && !o.exitUncertain
}

// Logout must never cancel a pending result or revoke the session of an
// integrated round. Local logout can still close a standalone classic host
// presence, for which the old interface has no separate withdraw action.
func (c *Controller) logoutBlocked(remote bool) bool {
	c.runtime.mu.Lock()
	defer c.runtime.mu.Unlock()
	p := c.runtime.presence
	return c.runtime.networkPair != "" || c.runtime.observation != nil || p != nil && (remote || p.integrated)
}

func (c *Controller) CheckNetworkStart(ctx context.Context) error {
	c.runtime.transition.Lock()
	defer c.runtime.transition.Unlock()
	if !c.runtime.lobbyOpen {
		return errors.New("Die Lobby wurde getrennt.")
	}
	c.runtime.mu.Lock()
	occupied := c.runtime.observation != nil
	c.runtime.mu.Unlock()
	if occupied {
		return errors.New("Die Beobachtung der letzten Runde ist noch aktiv.")
	}
	ps, err := c.runtime.processes.Running(ctx)
	if err != nil {
		return errors.New("Der Spielprozess konnte nicht geprüft werden.")
	}
	if len(ps) != 0 {
		return errors.New("Beende zuerst die laufende Runde.")
	}
	return nil
}

func (c *Controller) NetworkWaiting(matchID string) error {
	s := c.confirmWaiting(matchID, true)
	if s.Error != "" {
		return errors.New(s.Error)
	}
	c.runtime.mu.Lock()
	defer c.runtime.mu.Unlock()
	p := c.runtime.presence
	if p == nil || p.matchID != matchID || p.state != portal.PresenceWaiting || !p.ready {
		return errors.New("Das Portal hat den Wartestatus nicht bestätigt.")
	}
	return nil
}

func (c *Controller) NetworkGuest(matchID string, present bool) {
	c.runtime.mu.Lock()
	defer c.runtime.mu.Unlock()
	if p := c.runtime.presence; p != nil && p.matchID == matchID {
		p.guestPresent = present
	}
}

// ManualStarted is called by the integrated launcher after the Roper process
// started. Only the confirmed PC host owns this generation. Never arm a
// watcher or derive a result from the process lifecycle.
func (c *Controller) ManualStarted(matchID string) error {
	c.runtime.transition.Lock()
	open := c.runtime.lobbyOpen
	c.runtime.transition.Unlock()
	if !open || !matchIDPattern.MatchString(matchID) {
		return errors.New("Keine zugehörige Roper-Begegnung in der Lobby.")
	}
	c.runtime.mu.Lock()
	stored, _, signedIn := c.session()
	p := c.runtime.presence
	if !signedIn || p == nil || p.matchID != matchID || !p.ready || p.closing ||
		c.runtime.observation != nil || !strings.EqualFold(p.account, stored.Player) {
		c.runtime.mu.Unlock()
		return errors.New("Für diese Roper-Partie fehlt eine bestätigte Hostmeldung.")
	}
	if p.manualStarted {
		c.runtime.mu.Unlock()
		return nil
	}
	m, ok := c.ownMatch(matchID)
	expires, err := time.Parse(time.RFC3339Nano, m.Expires)
	if !ok || m.Mode != "roper" || m.Role != portal.RoleHost || m.AppPaired ||
		!strings.EqualFold(m.Host, stored.Player) || m.State != portal.StatePaired ||
		m.Winner != nil || m.PCWinner != nil || !hasAction(m.Actions, "host-presence") ||
		err != nil || !expires.After(c.runtime.now()) || p.state != portal.PresenceWaiting || p.playAttempted {
		c.runtime.mu.Unlock()
		return errors.New("Die Roper-Partie ist für diesen PC-Host nicht mehr freigegeben.")
	}
	p.manualStarted = true
	p.cancel()
	generation := p.generation
	c.runtime.gameSeen[matchID] = stored.Player
	c.runtime.mu.Unlock()
	if err := c.playPresence(generation); err != nil {
		return errors.New(portalError(err))
	}
	return nil
}

// ManualEnded only closes the exact Roper host presence that was started.
// The host must still submit a result and the guest decides on the rating.
func (c *Controller) ManualEnded(matchID string) {
	c.runtime.mu.Lock()
	p := c.runtime.presence
	if p == nil || p.matchID != matchID || !p.manualStarted || p.closing {
		c.runtime.mu.Unlock()
		return
	}
	generation := p.generation
	stored, _, signedIn := c.session()
	same := signedIn && strings.EqualFold(p.account, stored.Player)
	c.runtime.mu.Unlock()
	if !same {
		c.invalidatePresence(generation, context.Canceled)
		return
	}
	c.closePresence(generation)
}

// CancelSetup abandons a pre-start attempt, not the portal pairing. Stop
// refreshing the temporary waiting lease, but never send the terminal
// "closed" for a round that the player can still open again.
func (c *Controller) CancelSetup(matchID string) {
	if matchID == "" {
		return
	}
	c.runtime.mu.Lock()
	defer c.runtime.mu.Unlock()
	if o := c.runtime.observation; o != nil && o.match.ID == matchID {
		if !o.integrated || o.gameSeen || o.held {
			return
		}
		o.presenceGen = 0
		o.cancelRequested = true
		o.cancel()
	}
	if p := c.runtime.presence; p != nil && p.matchID == matchID && p.state == portal.PresenceWaiting && !p.manualStarted {
		p.cancel()
		c.runtime.presence = nil
	}
}

// ArmNetwork waits for the real pre-game baseline. A successful request
// alone does not mean that the asynchronous watcher has read the files.
func (c *Controller) ArmNetwork(ctx context.Context, id, folder string, launched <-chan watch.Launch) error {
	if launched == nil || folder == "" {
		return errors.New("Der Startnachweis für die Netzwerkpartie fehlt.")
	}
	ready := make(chan error, 1)
	s := c.startObservationAt(id, folder, ready, launched)
	if s.Error != "" {
		return errors.New(s.Error)
	}
	if s.Observation == nil || !s.Observation.Active || s.Observation.MatchID != id {
		return errors.New("Die Rundenbeobachtung ist nicht aktiv.")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case <-ctx.Done():
		// Retire the lease while the waiting generation is still available.
		// The menu's later discard is intentionally idempotent.
		_ = c.WithdrawWaiting(id)
		c.CancelSetup(id)
		return ctx.Err()
	case err := <-ready:
		return err
	}
}
