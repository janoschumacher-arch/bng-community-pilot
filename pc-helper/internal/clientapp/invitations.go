package clientapp

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/secure"
)

// InvitationView links only to a match in this account's current Home view.
// Neither the previous IDs nor an unverified POST receipt reach the frontend.
type InvitationView struct {
	Opponent string `json:"opponent"`
	Mode     string `json:"mode"`
	Server   string `json:"server"`
	Room     string `json:"room"`
	State    string `json:"state"`
	MatchID  string `json:"matchId,omitempty"`
	Game     string `json:"game,omitempty"`
	BestOf   int    `json:"bestOf,omitempty"`
	Friendly bool   `json:"friendly,omitempty"`
}

type invitation struct {
	// Persist only in the protected invitation record, never in a view.
	SessionTag string
	Request    portal.MatchRequest
	// The original format travels with the protected marker. Keep it
	// out of the duplicate key: a changed selector must not resend.
	BestOf   int
	Friendly bool
	Verified bool // first round with authenticated format, kind and rating
	Before   []string
	Expected string
	Manual   bool // a previous process may have obtained an ID it could not save
}

// Match the portal's public Worms lobby fields before storing any input.
var inviteName = regexp.MustCompile(`^[!-~]{1,16}$`)
var inviteRoom = regexp.MustCompile(`^[ -~]{1,19}$`)

// A name alone cannot connect two sessions across a pilot reset. A
// receipt can still be recovered with a fresh token if the same match
// UUID is present in the authenticated list. Never infer that continuity
// from the name, game label or a new match with identical settings.
func invitationSession(token string) string {
	if token == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte("invitation/v1\x00"+token)))
}

func (i invitation) belongsTo(tag, player string, matches []MatchView) bool {
	if tag == "" {
		return false
	}
	if i.SessionTag == tag {
		return true
	}
	if !matchIDPattern.MatchString(i.Expected) {
		return false
	}
	for _, m := range matches {
		if m.ID == i.Expected && !m.Tournament && m.Role == portal.RoleGuest &&
			strings.EqualFold(player, m.Opponent) && strings.EqualFold(m.Host, i.Request.Opponent) &&
			m.Mode == i.Request.Mode && m.Server == i.Request.Server && m.Room == i.Request.Room {
			return true
		}
	}
	return false
}

func (i invitation) matches(r portal.MatchRequest) bool {
	return strings.EqualFold(i.Request.Opponent, r.Opponent) &&
		i.Request.Mode == r.Mode && i.Request.Server == r.Server && i.Request.Room == r.Room
}

func (i invitation) view(player string, matches []MatchView) InvitationView {
	r := i.Request
	v := InvitationView{Opponent: r.Opponent, Mode: r.Mode, Server: r.Server, Room: r.Room, State: "pending", BestOf: i.BestOf, Friendly: i.Friendly}
	var candidate *MatchView
	for j := range matches {
		m := &matches[j]
		if slices.Contains(i.Before, m.ID) {
			continue
		}
		if m.Tournament || m.Role != portal.RoleGuest || !strings.EqualFold(player, m.Opponent) ||
			!strings.EqualFold(r.Opponent, m.Host) || m.Mode != r.Mode || m.Room != r.Room ||
			m.Server != r.Server || !matchIDPattern.MatchString(m.ID) || m.Game == "" {
			continue
		}
		if m.State != "reserved" && m.State != portal.StatePaired && m.State != portal.StateReported {
			continue
		}
		if i.Expected != "" && m.ID != i.Expected {
			// A receipt or a recovered ID must never be replaced by
			// another reservation, even when the first is cancelled.
			v.State = "ambiguous"
			continue
		}
		if candidate != nil {
			v.State = "ambiguous"
			return v
		}
		candidate = m
	}
	if candidate != nil {
		v.State, v.MatchID, v.Game = "found", candidate.ID, candidate.Game
	}
	return v
}

// The regular Windows runtime already holds an exclusive lock on StateDir.
// Keep the write-ahead marker under the same user protection as the session,
// separately for each portal and account. Tests without a state dir use RAM.
type invitationFile struct {
	Owner   string
	Entries []invitation
	Resume  bool // one-shot permission written only on a clean shutdown
}

func (c *Controller) invitationStore(player string) (secure.Keeper, string) {
	owner := fmt.Sprintf("%x", sha256.Sum256([]byte(c.portalAddress+"\x00"+player)))
	return secure.NewKeeper(filepath.Join(filepath.Dir(c.runtime.configPath), "invitations-"+owner+".dat")), owner
}

func (c *Controller) loadInvitations(player, token string, matches []MatchView) {
	tag := invitationSession(token)
	c.mu.RLock()
	entries, loaded := c.invitations[player]
	dirty := c.unsavedInvitations[player]
	c.mu.RUnlock()
	if !loaded && c.runtime.configPath != "" {
		var f invitationFile
		store, owner := c.invitationStore(player)
		raw, err := store.Load()
		if err != nil || raw != nil && (json.Unmarshal(raw, &f) != nil || f.Owner != owner || len(f.Entries) == 0) {
			return
		}
		entries = f.Entries
		for _, i := range entries {
			// Zero belongs only to the original, format-less v1 request.
			if i.BestOf != 3 && !(i.Friendly && i.BestOf == 1 || !i.Friendly && i.BestOf == 0) {
				return
			}
		}
		// A pre-POST marker may outlive a receipt that could not be saved.
		// Only a clean shutdown attests that no ID was known. Consume that
		// permission on disk before attempting any association in this run.
		if len(entries) > 0 && (!f.Resume || !c.persistInvitations(player, entries, false)) {
			for j := range entries {
				if entries[j].Expected == "" {
					entries[j].Manual = true
				}
			}
		}
	}
	if !loaded {
		c.mu.Lock()
		if c.invitations == nil {
			c.invitations = make(map[string][]invitation)
		}
		c.invitations[player] = entries
		c.mu.Unlock()
	}
	// A later Refresh or Restore can be the first successful read. Once
	// identified, never switch to a newer invitation with the same details.
	var pinned []invitation
	for j, i := range entries {
		// Home alone cannot prove the length or rating of a series.
		if i.BestOf != 0 || i.Expected != "" || i.Manual || !i.belongsTo(tag, player, matches) {
			continue
		}
		v := i.view(player, matches)
		if v.State != "found" {
			continue
		}
		if pinned == nil {
			pinned = slices.Clone(entries)
		}
		pinned[j].Expected = v.MatchID
	}
	// A closed first round can disappear from the recent list. Retire only
	// proven receipts while their exact, closed Home row is still present.
	closed := func(i invitation) bool {
		return i.BestOf != 0 && i.Verified && i.Expected != "" && i.closedSeriesRound(player, matches)
	}
	if slices.ContainsFunc(entries, closed) {
		if pinned == nil {
			pinned = slices.Clone(entries)
		}
		pinned = slices.DeleteFunc(pinned, closed)
	}
	if pinned != nil {
		c.pinInvitations(player, pinned)
	} else if dirty {
		c.saveInvitations(player, entries)
	}
}

// The process lock still belongs to this controller. Preserve manual-only
// entries and never let another controller's later Close overwrite this file.
func (c *Controller) finishInvitations() {
	for player, entries := range c.invitations {
		if c.unsavedInvitations[player] || slices.ContainsFunc(entries, func(i invitation) bool { return i.Expected == "" && !i.Manual }) {
			c.persistInvitations(player, entries, true)
		}
	}
}

// A failed second write must not roll back a receipt or an ID discovered by
// Refresh to the less specific request. Retry on the next Home or Close.
func (c *Controller) pinInvitations(player string, entries []invitation) bool {
	if c.saveInvitations(player, entries) {
		return true
	}
	c.mu.Lock()
	if c.unsavedInvitations == nil {
		c.unsavedInvitations = make(map[string]bool)
	}
	c.unsavedInvitations[player] = true
	c.invitations[player] = entries
	c.mu.Unlock()
	return false
}

// All updates run under the foreground commands semaphore. No I/O holds mu.
func (c *Controller) saveInvitations(player string, entries []invitation) bool {
	if !c.persistInvitations(player, entries, false) {
		return false
	}
	c.mu.Lock()
	delete(c.unsavedInvitations, player)
	c.invitations[player] = entries
	c.mu.Unlock()
	return true
}

func (c *Controller) persistInvitations(player string, entries []invitation, resume bool) bool {
	if c.runtime.configPath != "" {
		store, owner := c.invitationStore(player)
		if len(entries) == 0 {
			if store.Clear() != nil {
				return false
			}
		} else {
			raw, err := json.Marshal(invitationFile{Owner: owner, Entries: entries, Resume: resume})
			if err != nil || store.Save(raw) != nil {
				return false
			}
		}
	}
	return true
}

// CreateMatch also handles an explicit recheck of an uncertain invitation.
// The portal creates a new UUID on every POST, even for the same two players.
func (c *Controller) CreateMatch(opponent, mode, server, room string) Snapshot {
	return c.invite(opponent, mode, server, room, 0, false, 0)
}

// CreateBestOfThree is deliberately separate from the legacy invitation.
// No ordinary reservation can substitute for an unsupported series request.
func (c *Controller) CreateBestOfThree(opponent, mode, server, room string, accountRevision uint64) Snapshot {
	return c.invite(opponent, mode, server, room, 3, false, accountRevision)
}

// A friendly always requires explicit terms, even for a single round.
func (c *Controller) CreateFriendly(opponent, mode, server, room string, bestOf int, accountRevision uint64) Snapshot {
	if bestOf != 1 && bestOf != 3 {
		return c.localActionError("Keine neue Einladung.", "Wähle Best-of-1 oder Best-of-3.")
	}
	return c.invite(opponent, mode, server, room, bestOf, true, accountRevision)
}

func (c *Controller) invite(opponent, mode, server, room string, bestOf int, friendly bool, revision uint64) Snapshot {
	req, err := validMatchRequest(opponent, mode, server, room)
	if err != nil {
		return c.localActionError("Begegnung wird erstellt …", err.Error())
	}
	if !inviteName.MatchString(req.Opponent) || !inviteRoom.MatchString(req.Room) {
		return c.localActionError("Keine neue Einladung.", "Prüfe den Spielernamen und den Raum. Verwende bis zu 16 Zeichen ohne Leerzeichen für den Namen und bis zu 19 Zeichen für den Raum, jeweils ohne Umlaute.")
	}
	if !c.beginAction("Begegnung wird erstellt …") {
		return c.cancelled()
	}
	stored, restored, ok := c.session()
	if !ok || stored.Player == "" {
		return c.finish("Anmeldung erforderlich.", "Bitte melde dich zuerst mit deinem Zugangscode an.")
	}
	player := stored.Player
	if bestOf != 0 && !c.activeAccountRevision(stored, revision) {
		return c.finish("Keine neue Einladung.", changedInvitationAccount)
	}
	tag := invitationSession(stored.Token)
	find := func(list []invitation, current []MatchView) int {
		return slices.IndexFunc(list, func(i invitation) bool {
			return i.matches(req) && i.belongsTo(tag, player, current)
		})
	}
	c.mu.RLock()
	wasCheck := find(c.invitations[player], c.matches) >= 0
	c.mu.RUnlock()
	// Include invitations made from other devices since the last UI refresh.
	home, err := c.accountHome(stored, restored)
	if err != nil {
		if unauthorized(err) {
			return c.finishExpired("Die Sitzung ist abgelaufen. Bitte melde dich erneut an.")
		}
		return c.finish("Keine neue Einladung. Der Abgleich ist fehlgeschlagen.", portalError(err))
	}
	c.mu.RLock()
	entries, loaded := c.invitations[player]
	entries = slices.Clone(entries)
	matches := c.matches
	if bestOf == 0 {
		revision = c.accountRevision
	}
	c.mu.RUnlock()
	if !loaded {
		return c.finish("Keine neue Einladung.", "Die gespeicherten Einladungen sind nicht lesbar. Prüfe deine Begegnungen.")
	}
	idx := find(entries, matches)
	check := idx >= 0
	if wasCheck && !check {
		// Refresh retired a completed series. Never turn the user's
		// explicit check into permission for a new POST.
		return c.finish("Keine neue offene Einladung gefunden. Es wurde nichts gesendet. Bei Bedarf kannst du erneut einladen.", "")
	}
	if bestOf != 0 && !c.activeAccountRevision(stored, revision) {
		return c.finish("Keine neue Einladung.", changedInvitationAccount)
	}
	if check {
		// An explicit recheck always inspects the original request, even
		// when the player switched formats after losing a response.
		bestOf = entries[idx].BestOf
	} else if bestOf != 0 {
		canonical, ok := seriesOpponent(home, req.Opponent)
		if !ok {
			if friendly {
				return c.finish("Keine neue Einladung.", "Wähle für ein Freundschaftsspiel einen anderen Spieler aus der aktuellen Gegnerliste.")
			}
			return c.finish("Keine neue Einladung.", "Wähle für ein Best-of-3 einen anderen Spieler aus der aktuellen Gegnerliste.")
		}
		req.Opponent = canonical
	}
	const storageError = "Die Einladung konnte lokal nicht gesichert werden. Prüfe deine Begegnungen."
	const unresolved = "Einladung ungeklärt. Bitte prüfe sie vor einem weiteren Versand."
	created := false
	var receipt portal.MatchCreated
	if !check {
		task := invitation{Request: req, SessionTag: tag, BestOf: bestOf, Friendly: friendly}
		// A previous session may have lost its receipt. Do not resend or
		// attribute its marker to this account when a candidate is open.
		if slices.ContainsFunc(entries, func(i invitation) bool { return i.matches(req) }) &&
			task.view(player, matches).State != "pending" {
			return c.finish("Keine neue Einladung.", "Es gibt eine passende offene Begegnung. Prüfe die Begegnungsliste.")
		}
		for _, m := range matches {
			task.Before = append(task.Before, m.ID)
		}
		idx = len(entries)
		entries = append(entries, task)
		if !c.saveInvitations(player, entries) {
			return c.finish("Keine neue Einladung.", storageError)
		}
		var postErr error
		if bestOf != 0 {
			receipt, postErr = c.reserveFirstSeries(stored, revision, task, home.Seeking)
			if errors.Is(postErr, portal.ErrFirstSeriesNotSent) && receipt.ID == "" {
				saved := c.saveInvitations(player, entries[:idx])
				if unauthorized(postErr) {
					return c.finishExpired("Die Sitzung ist abgelaufen. Bitte melde dich erneut an.")
				}
				if !saved {
					return c.finish("Keine neue Einladung.", storageError)
				}
				return c.finish("Keine neue Einladung.", firstSeriesError(postErr, friendly))
			}
		} else {
			receipt, postErr = c.portal.CreateMatch(c.ctx, stored.Token, req)
		}
		var api *portal.APIError
		if errors.As(postErr, &api) && api.Status >= 400 && api.Status < 500 && api.Status != http.StatusRequestTimeout {
			saved := c.saveInvitations(player, entries[:idx])
			if unauthorized(postErr) {
				return c.finishExpired("Die Sitzung ist abgelaufen. Bitte melde dich erneut an.")
			}
			if !saved {
				return c.finish("Einladung abgelehnt.", storageError)
			}
			if bestOf != 0 {
				return c.finish("Einladung abgelehnt.", firstSeriesError(postErr, friendly))
			}
			return c.finish("Einladung abgelehnt.", portalError(postErr))
		}
		if postErr == nil && matchIDPattern.MatchString(receipt.ID) {
			created = true
			entries = slices.Clone(entries)
			entries[idx].Expected = receipt.ID
			if !c.pinInvitations(player, entries) {
				return c.finish("Reservierung erhalten.", storageError)
			}
		}
		if _, err = c.accountHome(stored, restored); err != nil {
			if unauthorized(err) {
				return c.finishExpired("Die Aktion wurde gesendet. Die Sitzung ist danach abgelaufen. Bitte melde dich erneut an.")
			}
			status := unresolved
			if created && bestOf == 0 {
				status = "Begegnung erstellt. Bitte prüfe die Einladung."
			}
			return c.finish(status, portalError(err))
		}
		c.mu.RLock()
		matches = c.matches
		entries = c.invitations[player]
		c.mu.RUnlock()
		// A different, now closed series may have been retired.
		idx = find(entries, matches)
		if idx < 0 {
			return c.finish("Übersicht aktualisiert.", unresolved)
		}
	}
	entry := entries[idx]
	view := entry.view(player, matches)
	focus := func(reply Snapshot) Snapshot {
		// Rechecks may recover a matching invitation without a receipt.
		// They must never navigate automatically or select by name.
		if !created || view.MatchID != receipt.ID {
			return reply
		}
		return c.focusCreatedMatch(reply, revision, MatchView{ID: receipt.ID, Role: portal.RoleGuest,
			Opponent: player, Host: req.Opponent, Mode: req.Mode, Server: req.Server, Room: req.Room})
	}
	if entry.Manual && view.State != "pending" {
		return c.finish("Keine neue Einladung.", "Die Einladung ist nicht sicher zugeordnet. Prüfe die Begegnungsliste. Es wurde nichts erneut gesendet.")
	}
	switch view.State {
	case "ambiguous":
		return c.finish("Mehrere mögliche Begegnungen.", "Wähle die passende Begegnung aus der Liste. Die Einladung wurde nicht wiederholt.")
	case "found":
		if bestOf != 0 {
			return focus(c.verifyFirstSeries(stored, entries, idx, view, created))
		}
		if !created {
			if entry.Expected == "" {
				return c.finish("Einladung gefunden.", storageError)
			}
			return c.finish("Einladung gefunden · "+view.Game+" · Übersicht aktualisiert.", "")
		}
	default:
		if bestOf != 0 && entry.Expected != "" && !entry.closedSeriesRound(player, matches) {
			return c.finish("Übersicht aktualisiert.", unresolved)
		}
		if !check || entry.Expected != "" && !slices.ContainsFunc(matches, func(m MatchView) bool { return m.ID == entry.Expected }) {
			return c.finish("Übersicht aktualisiert.", unresolved)
		}
	}
	// Confirmed normal success, or an explicit check found no open match.
	// In the latter case only a subsequent deliberate action may send again.
	entries = slices.Delete(slices.Clone(entries), idx, idx+1)
	if !c.saveInvitations(player, entries) {
		return c.finish("Übersicht aktualisiert.", storageError)
	}
	if check {
		return c.finish("Keine neue offene Einladung gefunden. Es wurde nichts gesendet. Bei Bedarf kannst du erneut einladen.", "")
	}
	return focus(c.finish("Begegnung erstellt. Übersicht aktualisiert.", ""))
}
