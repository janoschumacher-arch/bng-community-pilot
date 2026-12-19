package clientapp

import (
	"context"
	"errors"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/report"
	"bngpilot/pc-helper/internal/w2file"
)

type communityAPI interface {
	Community(context.Context, string, portal.CommunityRequest) (portal.CommunityData, error)
	WithdrawWaiting(context.Context, string, string, string) error
}

// CommunityReply goes only to the initiating call, never to client:snapshot.
// The two explicit code requests have no background or automatic equivalent.
type CommunityReply struct {
	PostsChanged bool                     `json:"postsChanged,omitempty"`
	Avatar       *portal.Avatar           `json:"avatar,omitempty"`
	Assignment   *portal.ReportAssignment `json:"assignment,omitempty"`
	Data         portal.CommunityData     `json:"data"`
	Error        string                   `json:"error"`
	Message      string                   `json:"message"`
}

func communityError(action string, err error) string {
	if errors.Is(err, portal.ErrLeagueGameChanged) {
		return portal.ErrLeagueGameChanged.Error()
	}
	var api *portal.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case 400:
			if action == "league-propose" {
				return "Prüfe die Terminfristen und ob beide Termine auch in deiner Portalzeitzone auf verschiedene Tage fallen."
			}
			return "Überprüfe Namen, Zeichensatz und Eingaben."
		case 403:
			return "Diese Aktion ist für dein Konto nicht freigegeben."
		case 404:
			switch action {
			case "profile":
				return "Dieses Spielerprofil wurde nicht gefunden."
			case "match", "pair-code", "tournament", "league-game", "league-game-match", "league-game-report", "league-round-report":
				return "Der Eintrag ist nicht mehr verfügbar."
			default:
				return "Das Portal bietet diese Funktion noch nicht an."
			}
		case 409:
			if action == "register" {
				return "Dieser Spielername ist bereits vergeben."
			}
			return "Der Stand hat sich geändert oder die Aktion ist gerade nicht möglich. Bitte aktualisieren."
		case 410:
			return "Die Begegnung ist abgelaufen oder wurde bereits gekoppelt."
		case 429:
			return "Zu viele Anfragen. Bitte warte vor dem nächsten Versuch."
		}
	}
	return portalError(err)
}

func (c *Controller) Community(req portal.CommunityRequest) CommunityReply {
	// Specialized actions below do not all use CommunityRequest.Valid.
	if req.DecisionRef != "" && req.Action != "winner" && req.Action != "reopen" {
		return CommunityReply{Error: "Diese Auswahl gehört zu einer anderen Ansicht."}
	}
	if req.Design != nil && req.Action != "league-save" {
		return CommunityReply{Error: "Diese Auswahl gehört zu einer anderen Ansicht."}
	}
	if req.Rivals && !req.AllowsRivals() {
		return CommunityReply{Error: "Diese Auswahl gehört zu einer anderen Ansicht."}
	}
	if req.Action != "create-cup" && (req.Scoring != "" || req.BestOf != 0) {
		return CommunityReply{Error: "Überprüfe Namen, Zeichensatz und Eingaben."}
	}
	if req.Action != "league-propose" && (req.Slot1 != "" || req.Slot2 != "") {
		return CommunityReply{Error: "Termine können nur in der eigenen Titelpaarung vorgeschlagen werden."}
	}
	switch req.Action {
	case "league-nominate":
		return c.nominateLeagueHonor(req)
	case "league-posts", "league-game-report", "league-round-report",
		"league-add-gallery", "league-add-favorite", "league-add-report",
		"league-edit-gallery", "league-edit-favorite", "league-edit-report",
		"league-delete-gallery", "league-delete-favorite", "league-delete-report":
		return c.manageLeaguePosts(req)
	case "league-editor", "league-save":
		return c.designLeagueProfile(req)
	case "league-guest", "league-guest-edit", "league-guest-delete":
		return c.writeLeagueGuest(req)
	case "cup-series":
		return c.roundSeries(req)
	case "network-report":
		return c.networkReport(req)
	case "open-series":
		return c.openSeries(req)
	case "league-interrupt-prepare", "league-interrupt":
		return c.leagueInterrupt(req)
	case "league-paused", "league-resume":
		return c.leagueResume(req)
	case "league-title-prepare", "league-title-create", "league-title-open":
		return c.titleRound(req)
	}
	if req.Action == "league-goal" || titleChoice(req.Action) != "" || scheduleAction(req.Action) != "" {
		return c.changePersonalLeague(req)
	}
	if req.Action == "league-game" || req.Action == "league-game-match" || req.Action == "league-title-result" {
		return c.readLeague(req)
	}
	if req.Ref != "" {
		return CommunityReply{Error: "Diese Auswahl gehört zu einer anderen Ansicht."}
	}
	if req.Days != 0 && req.Action != "league-records" {
		return CommunityReply{Error: "Der Zeitraum ist nur im Rekordbuch verfügbar."}
	}
	if req.Action == "avatar" {
		return c.communityAvatar(req)
	}
	if req.Action == "league-table" || req.Action == "league-profile" || req.Action == "league-records" || req.Action == "league-personal" {
		return c.readLeague(req)
	}
	if req.Action == "round-series" {
		return c.roundSeries(req)
	}
	// The bracket or creation form may outlive its organizer's session. Keep the local
	// revision out of the generic portal request, even on a retry.
	var bracketRevision uint64
	if req.Action == "winner" || req.Action == "reopen" || req.Action == "create-cup" {
		bracketRevision, req.AccountRevision = req.AccountRevision, 0
		if bracketRevision == 0 {
			return CommunityReply{Error: "Die Anmeldung hat sich geändert."}
		}
	}
	if req.Action == "winner" || req.Action == "reopen" {
		want := portal.CommunityRequest{Action: req.Action, ID: req.ID, Pair: req.Pair, DecisionRef: req.DecisionRef}
		if req.Action == "winner" {
			want.Winner, want.Score = req.Winner, req.Score
		}
		if req != want || req.Pair > 1<<53-1 || len(req.Score) > 12 ||
			strings.IndexFunc(req.Score, func(r rune) bool { return r < ' ' || r > '~' }) >= 0 {
			return CommunityReply{Error: "Überprüfe Namen, Zeichensatz und Eingaben."}
		}
	}
	api, ok := c.portal.(communityAPI)
	if !ok || (!req.Valid() && req.Action != "manual" && req.Action != "assign-report") {
		return CommunityReply{Error: "Diese Portalfunktion ist nicht verfügbar."}
	}
	if !c.beginAction("Portal wird abgefragt …") {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(text string) CommunityReply {
		c.finish("Portalaktion nicht ausgeführt.", text)
		return CommunityReply{Error: text}
	}
	stored, restored, signedIn := c.session()
	if !req.Public() && !signedIn {
		return fail("Melde dich zuerst an.")
	}
	if bracketRevision != 0 && (stored.Player == "" || !c.activeAccountRevision(stored, bracketRevision) ||
		restored && c.Snapshot().Auth.SessionIssue != "") {
		return fail("Die Anmeldung hat sich geändert.")
	}
	if req.Action == "register" && signedIn {
		return fail("Melde dich vor einer Registrierung ab.")
	}
	if req.Action == "logout" && c.logoutBlocked(true) {
		return fail("Beende zuerst die laufende Runde, die Beobachtung oder das offene Angebot.")
	}
	// Only a request carrying this session can establish that it expired.
	// Public profiles, for example, do use the token when signed in.
	token := stored.Token
	if (req.Action == "tournaments" || req.Action == "tournament") && signedIn {
		bracketRevision = c.Snapshot().Auth.AccountRevision
	}
	if req.Action == "ladder" || req.Action == "capabilities" {
		token = ""
	}
	var data portal.CommunityData
	var err error
	switch req.Action {
	case "assign-report":
		data, err = c.assignReport(api, stored.Player, token, req)
	case "manual":
		data, err = c.manualReport(api, stored.Player, token, req)
	default:
		data, err = api.Community(c.ctx, token, req)
	}
	// The initial bracket and its edits must stay with the same login,
	// even when the next account has the same player name.
	if req.Action == "create-cup" || data.CupSetup != nil || req.Action == "winner" ||
		req.Action == "reopen" || req.Action == "tournament" && signedIn {
		if !signedIn || !c.activeAccountRevision(stored, bracketRevision) ||
			restored && c.Snapshot().Auth.SessionIssue != "" ||
			data.CupSetup != nil && (req.Action != "tournaments" || data.CupSetup.Player != stored.Player) {
			return fail("Die Anmeldung hat sich geändert.")
		}
	}
	if err != nil {
		var local communityProblem
		if errors.As(err, &local) {
			return fail(local.Error())
		}
		if token != "" && unauthorized(err) {
			s := c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.")
			return CommunityReply{Error: s.Error}
		}
		return fail(communityError(req.Action, err))
	}
	if req.Action == "tournament" {
		restrictPairings(data.Tournament, stored.Player)
	}
	message := "Portal aktualisiert."
	switch req.Action {
	case "logout":
		c.clearGameSeen()
		c.clearMemory()
		if err := c.store.Clear(); err != nil {
			return fail("Die Sitzung wurde beendet. Die lokale Sitzungsdatei konnte nicht entfernt werden.")
		}
		message = "Die Sitzung wurde beendet."
	case "manual", "assign-report":
		message = "Meldung lokal gespeichert. Die Zustellung erfolgt im Hintergrund."
	case "start", "winner", "reopen", "end":
		_, refreshErr := c.accountHome(stored, restored)
		if unauthorized(refreshErr) {
			s := c.finishExpired("Die Aktion wurde übernommen. Bitte melde dich erneut an.")
			return CommunityReply{Error: s.Error}
		}
		if refreshErr != nil {
			message = "Aktion übernommen. Aktualisiere später deine Begegnungen."
		}
	case "logout-others":
		message = "Alle anderen Portalsitzungen wurden beendet."
	case "chat":
		message = "Nachricht zur Übermittlung angenommen."
	case "settings":
		message = "Einstellungen gespeichert."
	}
	reply := CommunityReply{Data: data, Message: message}
	if req.Action == "match" {
		c.rememberGuestRef(stored, data.Match)
		c.runtime.mu.Lock()
		active := c.reportBlockedLocked(req.ID)
		c.runtime.mu.Unlock()
		if active {
			reply.Data.Manual = false
		} else {
			reply.Assignment, _ = c.assignmentFor(stored.Player, data)
		}
	}
	c.finish(message, "")
	return reply
}

// An optional image must never block navigation, invalidate a session or
// overwrite the status of a foreground action. Drop late replies on logout.
func (c *Controller) communityAvatar(req portal.CommunityRequest) CommunityReply {
	api, ok := c.portal.(interface {
		Avatar(context.Context, string, string) *portal.Avatar
	})
	stored, _, signedIn := c.session()
	if !ok || !signedIn || req.AvatarAccount == "" || req.AvatarAccount != stored.Player || req.Name == "" {
		return CommunityReply{}
	}
	ctx, cancel := context.WithTimeout(c.ctx, 2*time.Second)
	defer cancel()
	image := api.Avatar(ctx, stored.Token, req.Name)
	current, _, active := c.session()
	if ctx.Err() != nil || !active || current.Player != stored.Player || current.Token != stored.Token ||
		image == nil || image.Name != req.Name {
		return CommunityReply{}
	}
	return CommunityReply{Avatar: image}
}

type communityProblem string

func (e communityProblem) Error() string { return string(e) }

func (c *Controller) reportBlockedLocked(id string) bool {
	o, p := c.runtime.observation, c.runtime.presence
	return c.runtime.networkPair == id || o != nil && o.match.ID == id || p != nil && p.matchID == id && p.manualStarted
}

func (c *Controller) assignmentFor(account string, data portal.CommunityData) (*portal.ReportAssignment, report.Entry) {
	m := data.Match
	if !c.runtime.enabled || m == nil || !strings.EqualFold(m.Self(), account) || !m.Expires.After(c.runtime.now()) {
		return nil, report.Entry{}
	}
	// A supplementary guest report must never become the primary report
	// of the other participant without a separate, explicit confirmation.
	if (m.Role == portal.RoleHost && !data.Manual) ||
		(m.Role == portal.RoleGuest && (m.PCWinner != nil || (m.State != portal.StatePaired && m.State != portal.StateReported))) {
		return nil, report.Entry{}
	}
	e, ok := c.runtime.ledger.Entry(m.ID)
	if !ok || e.State != report.Pending || e.Account != "" || e.Portal != c.portalAddress ||
		e.Game != m.Game || e.CapturedAt.IsZero() {
		return nil, report.Entry{}
	}
	return &portal.ReportAssignment{ID: m.ID, Game: m.Game, Role: m.Role, Host: m.Host, Guest: m.Opponent,
		Winner: e.Winner, Seconds: e.Seconds, CapturedAt: e.CapturedAt.UTC().Format(time.RFC3339Nano)}, e
}

func (c *Controller) assignReport(api communityAPI, account, token string, r portal.CommunityRequest) (portal.CommunityData, error) {
	var empty portal.CommunityData
	if r.Assignment == nil || !matchIDPattern.MatchString(r.ID) || r.Assignment.ID != r.ID {
		return empty, communityProblem("Prüfe zuerst die gespeicherte Meldung.")
	}
	data, err := api.Community(c.ctx, token, portal.CommunityRequest{Action: "match", ID: r.ID})
	if err != nil {
		return empty, err
	}
	approved, previous := c.assignmentFor(account, data)
	if approved == nil || *r.Assignment != *approved {
		return empty, communityProblem("Die Zuordnung ist nicht mehr aktuell. Prüfe Konto, Begegnung und Ergebnis erneut.")
	}
	c.runtime.mu.Lock()
	defer c.runtime.mu.Unlock()
	if c.reportBlockedLocked(r.ID) {
		return empty, communityProblem("Die Runde oder ihre Beobachtung läuft noch.")
	}
	entry, err := c.runtime.ledger.Assign(previous, account)
	if err != nil {
		return empty, communityProblem("Die bisherige Meldung konnte nicht zugeordnet werden.")
	}
	c.mu.Lock()
	c.recordMatchesLocked([]MatchView{matchView(*data.Match)})
	c.reports[r.ID] = entry
	c.revision++
	c.mu.Unlock()
	c.queueReport(r.ID)
	return portal.CommunityData{Action: "assign-report", Version: 1, ID: r.ID}, nil
}

// Use exactly the same durable, role-aware delivery as an observed round.
// Refresh missing or outdated permissions, for example after the guest
// signalled a silent Android app. A previously authorised host can still
// capture an offline report while its local match is valid.
func (c *Controller) manualReport(api communityAPI, account, token string, r portal.CommunityRequest) (portal.CommunityData, error) {
	var empty portal.CommunityData
	if !validManualScore(r) {
		return empty, communityProblem("Wähle das Ergebnis und die Dauer in Sekunden.")
	}
	if !c.runtime.enabled {
		return empty, communityProblem("Der lokale Meldungsspeicher ist nicht verfügbar.")
	}
	m, ok := c.ownMatch(r.ID)
	if !ok || m.State == "reserved" || (m.AppPaired && m.HostState != portal.PresenceClosed) {
		d, err := api.Community(c.ctx, token, portal.CommunityRequest{Action: "match", ID: r.ID})
		if err != nil {
			return empty, err
		}
		if d.Match == nil {
			return empty, portal.ErrProtocol
		}
		m = matchView(*d.Match)
	}
	expires, err := time.Parse(time.RFC3339Nano, m.Expires)
	if err != nil || !expires.After(c.runtime.now()) || m.State != portal.StatePaired ||
		m.Role != portal.RoleHost || !strings.EqualFold(m.Host, account) || (m.AppPaired && m.HostState != portal.PresenceClosed) {
		return empty, communityProblem("Nur der berechtigte Gastgeber kann dieses Ergebnis melden. Bitte aktualisieren.")
	}
	return c.storeManualReport(account, m, r)
}

func validManualScore(r portal.CommunityRequest) bool {
	return matchIDPattern.MatchString(r.ID) && r.Seconds >= 0 && r.Seconds <= 86400 &&
		(r.Winner == "pc" || r.Winner == "android" || r.Winner == "draw")
}

func (c *Controller) storeManualReport(account string, m MatchView, r portal.CommunityRequest) (portal.CommunityData, error) {
	var empty portal.CommunityData
	c.runtime.mu.Lock()
	defer c.runtime.mu.Unlock()
	if c.reportBlockedLocked(m.ID) {
		return empty, communityProblem("Die Runde oder ihre Beobachtung läuft noch.")
	}
	entry, err := c.runtime.ledger.HoldFor(account, m.ID, m.Game, c.portalAddress, w2file.Report{Winner: r.Winner, Seconds: r.Seconds}, c.runtime.now())
	if err != nil {
		return empty, communityProblem("Die Meldung konnte nicht gespeichert werden. Prüfe die bisherige Meldung und den lokalen Speicher.")
	}
	if entry.State != report.Pending {
		return empty, communityProblem("Die Meldung ist bereits abgeschlossen. Bitte aktualisieren.")
	}
	c.mu.Lock()
	// The network command can only select a current, verified Home row.
	// A single-row refresh would discard links for other ongoing series.
	if r.Action != "network-report" {
		c.recordMatchesLocked([]MatchView{m})
	}
	c.reports[m.ID] = entry
	c.revision++
	c.mu.Unlock()
	c.queueReport(m.ID)
	return portal.CommunityData{Action: "manual", Version: 1, ID: m.ID}, nil
}

// WithdrawWaiting retires a pre-start offer without closing the match. Only
// the lease returned for this generation may be withdrawn. Older portals
// return no lease and will expire the last heartbeat on their own.
func (c *Controller) WithdrawWaiting(matchID string) error {
	if !matchIDPattern.MatchString(matchID) {
		return errors.New("Ungültige Begegnung.")
	}
	c.runtime.presenceCall.Lock()
	stored, _, ok := c.session()
	c.runtime.mu.Lock()
	p := c.runtime.presence
	if !ok || p == nil || p.matchID != matchID || !strings.EqualFold(p.account, stored.Player) ||
		p.playAttempted || p.closing || p.state != portal.PresenceWaiting || c.gameSeenLocked(matchID, stored.Player) {
		c.runtime.mu.Unlock()
		c.runtime.presenceCall.Unlock()
		return nil
	}
	p.closing = true
	p.cancel()
	c.runtime.presence = nil
	if o := c.runtime.observation; o != nil && o.presenceGen == p.generation {
		o.presenceGen = 0
	}
	c.runtime.mu.Unlock()

	var err error
	api, supported := c.portal.(communityAPI)
	if supported && p.lease != "" {
		ctx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
		err = api.WithdrawWaiting(ctx, stored.Token, matchID, p.lease)
		cancel()
	}
	c.mu.Lock()
	if c.current != nil && c.current.Token == stored.Token {
		for i := range c.matches {
			if m := &c.matches[i]; m.ID == matchID && m.HostState == portal.PresenceWaiting {
				m.HostState, m.HostUntil = "", ""
				m.HostStateText = "Angebot zurückgezogen"
				if err != nil || !supported || p.lease == "" {
					m.HostStateText = "Wartemeldung wird nicht mehr erneuert"
				}
				c.revision++
			}
		}
	}
	c.mu.Unlock()
	c.runtime.presenceCall.Unlock()
	c.publish()
	if err != nil {
		return errors.New(communityError("withdraw-waiting", err))
	}
	return nil
}
