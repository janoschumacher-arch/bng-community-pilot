package clientapp

import (
	"context"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

// Only the explicit result dialog supplies this local command. Its card
// and account must still match Home, even offline. Never resolve an absent
// card via the generic community API or fall back to a different report.
func (c *Controller) networkReport(q portal.CommunityRequest) CommunityReply {
	want := portal.CommunityRequest{Action: "network-report", ID: q.ID, AccountRevision: q.AccountRevision,
		Mode: "roper", Ref: q.Ref, Name: q.Name, Server: q.Server, Room: q.Room, Winner: q.Winner, Seconds: q.Seconds}
	if !c.beginAction("Portal wird abgefragt …") {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(text string) CommunityReply {
		c.finish("Portalaktion nicht ausgeführt.", text)
		return CommunityReply{Error: text}
	}
	const changed = "Die Runde hat sich geändert. Prüfe den Serienstand erneut."
	if _, err := validMatchRequest(q.Name, q.Mode, q.Server, q.Room); err != nil || q != want || strings.TrimSpace(q.Ref) == "" {
		return fail(changed)
	}
	if !validManualScore(q) {
		return fail("Wähle das Ergebnis und die Dauer in Sekunden.")
	}
	stored, _, signedIn := c.session()
	if !signedIn || !c.activeAccountRevision(stored, q.AccountRevision) || stored.Player == "" {
		return fail("Die Anmeldung hat sich geändert.")
	}
	if !c.runtime.enabled {
		return fail("Der lokale Meldungsspeicher ist nicht verfügbar.")
	}
	m, ok := c.ownMatch(q.ID)
	card := portal.TitleMatch{ID: q.ID, Game: q.Ref, Mode: q.Mode, Role: portal.RoleHost, Host: stored.Player,
		Opponent: q.Name, Server: q.Server, Room: q.Room}
	// This local card check requires a paired, unexpired round without
	// an active presence, app, tournament or either player's score.
	if !ok || !c.interruptCard(q.ID, q.Mode, &card, false) {
		return fail(changed)
	}
	if !c.runtime.handoff.TryLock() {
		return fail("Die Runde oder ihre Beobachtung läuft noch.")
	}
	ctx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
	defer cancel()
	// Exclude game starts until the ledger owns the result. The process
	// scan may take time, so recheck the card and revision afterwards.
	if !c.interruptIdle(ctx, q.ID) || !c.activeAccountRevision(stored, q.AccountRevision) || !c.interruptCard(q.ID, q.Mode, &card, false) {
		c.runtime.handoff.Unlock()
		return fail(errReportSlot.Error())
	}
	data, err := c.storeManualReport(stored.Player, m, q)
	c.runtime.handoff.Unlock()
	if err != nil {
		return fail(err.Error())
	}
	const message = "Meldung lokal gespeichert. Die Zustellung erfolgt im Hintergrund."
	c.finish(message, "")
	return CommunityReply{Data: data, Message: message}
}
