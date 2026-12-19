// Package clientapp coordinates authentication and personal portal actions for
// local clients. It has no dependency on Wails or on a concrete UI toolkit.
package clientapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/report"
	"bngpilot/pc-helper/internal/session"
	"bngpilot/pc-helper/internal/w2file"
)

// Portal is the personal helper API used by the shell. Mine remains part of the
// interface for compatibility with the existing adapter; views use Home.
type Portal interface {
	Token(ctx context.Context, accessCode string) (string, error)
	Mine(ctx context.Context, token string) (portal.Mine, error)
	Home(ctx context.Context, token string) (portal.Home, error)
	CreateMatch(ctx context.Context, token string, request portal.MatchRequest) (portal.MatchCreated, error)
	ClaimHost(ctx context.Context, token, matchID string) (portal.HostClaim, error)
	Decision(ctx context.Context, token, matchID, action string) (portal.Receipt, error)
	Seek(ctx context.Context, token string, request portal.SeekRequest) (portal.Receipt, error)
	StopSeek(ctx context.Context, token string) (portal.Receipt, error)
	AcceptSeekSelection(ctx context.Context, token, host string, seek portal.Seek, allowLegacy bool) (portal.MatchCreated, error)
	Presence(ctx context.Context, token, matchID, state string) (portal.Receipt, error)
	PCReport(ctx context.Context, token, matchID string, value w2file.Report) (portal.Receipt, error)
}

// SessionStore keeps credentials behind the same interface as the DPAPI store.
type SessionStore interface {
	Load() (*session.Session, error)
	Save(session.Session) error
	Clear() error
}

// Options supplies platform storage and, in tests, a fake portal.
type Options struct {
	Portal     string
	Store      SessionStore
	Protection string
	NewPortal  func(address string) (Portal, error)
	OnSnapshot func(Snapshot)
	Runtime    RuntimeOptions
}

// AuthView is safe to expose to any frontend. It intentionally contains no
// credential, token or access-code field.
type AuthView struct {
	AccountRevision uint64 `json:"accountRevision"`
	SessionIssue    string `json:"sessionIssue,omitempty"`
	SignedIn        bool   `json:"signedIn"`
	Restored        bool   `json:"restored"`
	Player          string `json:"player"`
	Portal          string `json:"portal"`
	Protection      string `json:"protection"`
}

// MatchView is a frontend-safe whitelist of one Home match. Winner/Seconds are
// the host report; PCWinner/PCSeconds are the separate PC report. Actions only
// contains operations implemented by this shell.
type MatchView struct {
	decisionRef   string   // Never exposed to the WebView.
	Tournament    bool     `json:"tournament,omitempty"`
	Friendly      bool     `json:"friendly,omitempty"`
	ID            string   `json:"id"`
	Game          string   `json:"game"`
	Mode          string   `json:"mode"`
	State         string   `json:"state"`
	StateText     string   `json:"stateText"`
	Server        string   `json:"server"`
	ServerText    string   `json:"serverText"`
	Room          string   `json:"room"`
	Role          string   `json:"role"`
	RoleText      string   `json:"roleText"`
	Opponent      string   `json:"opponent"`
	Host          string   `json:"host"`
	Winner        *string  `json:"winner"`
	Seconds       *int     `json:"seconds"`
	PCWinner      *string  `json:"pcWinner"`
	PCSeconds     *int     `json:"pcSeconds"`
	Result        string   `json:"result"`
	HostReport    string   `json:"hostReport"`
	PCReport      string   `json:"pcReport"`
	Expires       string   `json:"expires"`
	AppPaired     bool     `json:"appPaired"`
	HostState     string   `json:"hostState"`
	HostStateText string   `json:"hostStateText"`
	HostUntil     string   `json:"hostUntil"`
	Actions       []string `json:"actions"`
	ActionNeeded  bool     `json:"actionNeeded"`
	ReviewNotice  string   `json:"reviewNotice,omitempty"`
}

// SeekView describes either the player's own search or a public search.
type SeekView struct {
	Player          int64  `json:"player"`
	Name            string `json:"name"`
	Mode            string `json:"mode"`
	Server          string `json:"server"`
	Room            string `json:"room"`
	Renewed         int64  `json:"renewed"`
	Checked         bool   `json:"checked,omitempty"`
	BestOf          int    `json:"bestOf,omitempty"`
	AccountRevision uint64 `json:"accountRevision,omitempty"` // Wails only
}

// HostView describes a waiting PC host without exposing implementation state.
type HostView struct {
	ID      string `json:"id"`
	Android string `json:"android"`
	Server  string `json:"server"`
	Room    string `json:"room"`
	Game    string `json:"game"`
	Until   string `json:"until"`
}

// Snapshot is the complete frontend-safe state. No internal session is embedded.
type Snapshot struct {
	Revision        uint64            `json:"revision"`
	Auth            AuthView          `json:"auth"`
	Matches         []MatchView       `json:"matches"`
	FocusMatchID    string            `json:"focusMatchId,omitempty"` // Direct reply only, never published.
	Rematch         *RematchView      `json:"rematch,omitempty"`
	Invitations     []InvitationView  `json:"invitations,omitempty"`
	Opponents       []string          `json:"opponents"`
	OwnSeek         *SeekView         `json:"ownSeek"`
	OwnSeekRevision string            `json:"ownSeekRevision,omitempty"`
	Seeking         []SeekView        `json:"seeking"`
	Hosts           []HostView        `json:"hosts"`
	Config          RuntimeConfigView `json:"config"`
	Observation     *ObservationView  `json:"observation"`
	Reports         []ReportView      `json:"reports"`
	Busy            bool              `json:"busy"`
	Status          string            `json:"status"`
	Error           string            `json:"error"`
}

// Controller owns the secret session internally. commands is a semaphore, not
// a mutex: it serializes UI commands while network and file operations run
// without any state mutex held.
type Controller struct {
	ctx    context.Context
	cancel context.CancelFunc

	portalAddress string
	portal        Portal
	store         SessionStore
	protection    string
	onSnapshot    func(Snapshot)
	commands      chan struct{}
	closeOnce     sync.Once

	mu       sync.RWMutex
	revision uint64
	current  *session.Session
	matches  []MatchView
	// Only corroborated match IDs belong to a session. A new pilot can
	// reuse both the portal address and a previous player's display name.
	homePending        bool // restored credentials still awaiting a complete account overview
	verifiedMatches    map[string]bool
	decisionChecks     map[string]bool
	guestRefRequired   map[string]bool
	seriesRounds       map[string]seriesRound
	accountRevision    uint64 // local counter, never derived from credentials
	sessionExpired     bool
	invitations        map[string][]invitation
	unsavedInvitations map[string]bool
	opponents          []string
	ownSeek            *SeekView
	ownSeekRevision    string
	ownSeekChecked     bool // Once available, require checked writes for this session.
	seeking            []SeekView
	hosts              []HostView
	restored           bool
	busy               bool
	status             string
	failure            string

	pollCancel      context.CancelFunc
	pollAfter       time.Time
	detailPollAfter time.Time
	pollPaused      bool

	runtime          runtimeState
	config           RuntimeConfigView
	observation      *ObservationView
	observationOwner string // protected by mu, never exposed in the snapshot
	reports          map[string]report.Entry
	rematches        map[string]*rematchGuard         // accessed under the commands semaphore
	titleOffers      map[string]map[string]titleOffer // same semaphore, no persistent credentials
	resumeOffers     map[string]resumeOffer           // one displayed list under the command semaphore
	seriesHostOffers map[string]seriesHostOffer       // opened list, under the commands semaphore
	interruptOffer   *interruptOffer                  // one confirmation for a single paired round
}

var matchIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// New validates the portal address before constructing any adapter. HTTPS is
// required everywhere except loopback HTTP, as enforced by portal.NewClient.
func New(parent context.Context, opts Options) (*Controller, error) {
	if opts.Store == nil {
		return nil, errors.New("kein Sitzungsspeicher konfiguriert")
	}
	address := strings.TrimSpace(opts.Portal)
	if address == "" {
		address = portal.DefaultPortal
	}
	checked, err := portal.NewClient(address)
	if err != nil {
		return nil, err
	}
	var adapter Portal = checked
	if opts.NewPortal != nil {
		adapter, err = opts.NewPortal(checked.Portal())
		if err != nil {
			return nil, errors.New("der Portaladapter konnte nicht erstellt werden")
		}
		if adapter == nil {
			return nil, errors.New("der Portaladapter fehlt")
		}
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	c := &Controller{
		ctx:           ctx,
		cancel:        cancel,
		portalAddress: checked.Portal(),
		portal:        adapter,
		store:         opts.Store,
		protection:    opts.Protection,
		onSnapshot:    opts.OnSnapshot,
		commands:      make(chan struct{}, 1),
		revision:      1,
		matches:       make([]MatchView, 0),
		opponents:     make([]string, 0),
		seeking:       make([]SeekView, 0),
		hosts:         make([]HostView, 0),
		status:        "Bereit.",
	}
	if err := c.initRuntime(opts.Runtime); err != nil {
		cancel()
		return nil, err
	}
	c.commands <- struct{}{}
	return c, nil
}

// Close cancels portal work and waits for an active command to leave the store.
// It is intentionally not exposed through the Wails bridge.
func (c *Controller) Close() {
	c.closeRuntime()
	c.closeOnce.Do(func() {
		c.cancel()
		// An adapter that ignores context must finish before the final write.
		<-c.commands
		c.finishInvitations()
		c.commands <- struct{}{}
	})
	c.waitRuntime()
}

// Snapshot returns a deep copy of the whitelist state.
func (c *Controller) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.snapshotLocked()
}

// Keep the process interlock visible after session expiry or an account
// switch. Match identifiers, results and timeline belong to the player
// who armed the observation, even when both players share one computer.
func (c *Controller) observationViewLocked() *ObservationView {
	if c.observation == nil {
		return nil
	}
	if c.current != nil && strings.EqualFold(c.observationOwner, c.current.Player) && c.verifiedMatches[c.observation.MatchID] {
		return cloneObservation(c.observation)
	}
	if !c.observation.Active {
		return nil
	}
	return &ObservationView{Active: true, State: c.observation.State, StateText: "Eine laufende Beobachtung sperrt einen weiteren Start.",
		Timeline: []ObservationEventView{}}
}

func (c *Controller) clearFinishedObservationLocked() {
	if c.observation != nil && !c.observation.Active &&
		(c.current == nil || !strings.EqualFold(c.observationOwner, c.current.Player) || !c.verifiedMatches[c.observation.MatchID]) {
		c.observation = nil
		c.observationOwner = ""
	}
}

// An individual report lookup may record a match before a complete Home
// has been authenticated. Neither a token nor that lookup verifies Home.
func (c *Controller) awaitingHomeLocked() bool {
	return c.restored && (c.homePending || c.verifiedMatches == nil)
}

func (c *Controller) snapshotLocked() Snapshot {
	issue := ""
	switch {
	case c.sessionExpired:
		issue = "expired"
	case c.current != nil && c.pollPaused:
		issue = "check"
	case c.current != nil && c.awaitingHomeLocked():
		issue = "unverified"
	}
	view := Snapshot{
		Revision: c.revision,
		Auth: AuthView{
			AccountRevision: c.accountRevision,
			SessionIssue:    issue,
			SignedIn:        c.current != nil,
			Restored:        c.current != nil && c.restored,
			Portal:          c.portalAddress,
			Protection:      c.protection,
		},
		Matches:         cloneMatches(c.matches),
		Opponents:       append([]string(nil), c.opponents...),
		OwnSeek:         cloneSeek(c.ownSeek),
		OwnSeekRevision: c.ownSeekRevision,
		Seeking:         append([]SeekView(nil), c.seeking...),
		Hosts:           append([]HostView(nil), c.hosts...),
		Config:          c.config,
		Observation:     c.observationViewLocked(),
		Reports:         c.reportViewsLocked(),
		Busy:            c.busy,
		Status:          c.status,
		Error:           c.failure,
	}
	if c.current != nil {
		view.Auth.Player = c.current.Player
		for i := range view.Seeking {
			if view.Seeking[i].Checked {
				view.Seeking[i].AccountRevision = c.accountRevision
			}
		}
		manual := false
		tag := invitationSession(c.current.Token)
		for _, entry := range c.invitations[c.current.Player] {
			if c.verifiedMatches == nil || !entry.belongsTo(tag, c.current.Player, c.matches) {
				continue
			}
			manual = manual || entry.Manual
			invite := entry.view(c.current.Player, c.matches)
			if (entry.Expected == "" || entry.BestOf != 0 && (!entry.Verified || !c.verifiedMatches[invite.MatchID])) && invite.State == "found" {
				// A background poll can show new matches but cannot pin them on disk.
				invite.State, invite.MatchID, invite.Game = "pending", "", ""
			}
			view.Invitations = append(view.Invitations, invite)
		}
		if !view.Busy && view.Error == "" {
			if len(view.Invitations) > 0 && c.unsavedInvitations[c.current.Player] {
				view.Status += " Eine Einladung ist nur im Arbeitsspeicher zugeordnet. Bitte aktualisiere die Begegnungen."
			} else if manual {
				view.Status += " Prüfe eine nicht sicher zugeordnete Einladung in der Begegnungsliste."
			}
		}
	}
	if view.Matches == nil {
		view.Matches = make([]MatchView, 0)
	}
	if view.Opponents == nil {
		view.Opponents = make([]string, 0)
	}
	if view.Seeking == nil {
		view.Seeking = make([]SeekView, 0)
	}
	if view.Hosts == nil {
		view.Hosts = make([]HostView, 0)
	}
	return view
}

func cloneMatches(matches []MatchView) []MatchView {
	views := make([]MatchView, len(matches))
	for i, match := range matches {
		views[i] = match
		views[i].Winner = cloneString(match.Winner)
		views[i].Seconds = cloneInt(match.Seconds)
		views[i].PCWinner = cloneString(match.PCWinner)
		views[i].PCSeconds = cloneInt(match.PCSeconds)
		views[i].Actions = append([]string(nil), match.Actions...)
		if views[i].Actions == nil {
			views[i].Actions = make([]string, 0)
		}
	}
	return views
}

func cloneSeek(seek *SeekView) *SeekView {
	if seek == nil {
		return nil
	}
	copy := *seek
	return &copy
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func (c *Controller) publish() {
	if c.onSnapshot == nil {
		return
	}
	c.onSnapshot(c.Snapshot())
}

func (c *Controller) begin(message string) bool {
	select {
	case <-c.commands:
	case <-c.ctx.Done():
		return false
	}
	c.markBusy(message)
	return true
}

// beginAction rejects a second click instead of queueing a duplicate mutation.
func (c *Controller) beginAction(message string) bool {
	select {
	case <-c.commands:
		c.markBusy(message)
		return true
	default:
		return false
	}
}

func (c *Controller) markBusy(message string) {
	c.mu.Lock()
	if c.pollCancel != nil {
		c.pollCancel()
	}
	c.revision++
	c.busy = true
	c.status = message
	c.failure = ""
	c.mu.Unlock()
	c.publish()
}

func (c *Controller) finish(status, failure string) Snapshot {
	c.mu.Lock()
	c.revision++
	c.busy = false
	c.status = status
	c.failure = failure
	view := c.snapshotLocked()
	c.mu.Unlock()
	if c.onSnapshot != nil {
		c.onSnapshot(view)
	}
	c.commands <- struct{}{}
	return view
}

func (c *Controller) cancelled() Snapshot {
	return c.Snapshot()
}

// homeAndApply orders a Home response and its application with local presence
// transitions. Error handlers run only after the lock has been released.
func (c *Controller) homeAndApply(token string, apply func(portal.Home)) (portal.Home, error) {
	c.runtime.presenceCall.Lock()
	defer c.runtime.presenceCall.Unlock()
	home, err := c.portal.Home(c.ctx, token)
	if err == nil && apply != nil {
		apply(home)
	}
	return home, err
}

// A saved token is bound to one account. Never expose another player's
// matches or invitation records on a mismatched Home response.
func (c *Controller) accountHome(stored session.Session, restored bool) (portal.Home, error) {
	home, err := c.homeAndApply(stored.Token, func(h portal.Home) {
		if h.Player == stored.Player {
			c.setHome(stored, h, restored)
		}
	})
	if err == nil && home.Player != stored.Player {
		return portal.Home{}, portal.ErrProtocol
	}
	return home, err
}

const (
	restorePendingStatus = "Gespeicherte Anmeldung geladen; Aktualisierung ausstehend."
	restoreSuccessStatus = "Gespeicherte Anmeldung wiederhergestellt."
)

// Restore validates a saved token with Home before showing personal data. On a
// network failure the protected session remains available for a later Refresh.
func (c *Controller) Restore() Snapshot {
	if !c.begin("Gespeicherte Anmeldung wird geprüft …") {
		return c.cancelled()
	}
	stored, err := c.store.Load()
	if err != nil {
		c.clearMemory()
		return c.finish("Anmeldung erforderlich.", "Die gespeicherte Anmeldung ist beschädigt oder nicht lesbar. Bitte melde dich erneut an.")
	}
	if stored == nil {
		c.clearMemory()
		return c.finish("Keine gespeicherte Anmeldung. Bitte gib deinen Zugangscode ein.", "")
	}
	if stored.Portal != c.portalAddress {
		c.clearMemory()
		return c.finish("Anmeldung erforderlich.", "Die gespeicherte Anmeldung gehört zu einem anderen Portal und wurde nicht verwendet.")
	}
	_, err = c.accountHome(*stored, true)
	if err != nil {
		if unauthorized(err) {
			return c.finishExpired("Die gespeicherte Anmeldung ist abgelaufen oder ungültig. Bitte melde dich erneut an.")
		}
		if errors.Is(err, portal.ErrProtocol) {
			c.clearMemory()
			return c.finish("Anmeldung nicht geprüft.", "Das Portal hat keine gültige Kontoübersicht geliefert. Bitte melde dich erneut an.")
		}
		c.setRestoredSession(*stored)
		return c.finish(restorePendingStatus, portalError(err))
	}
	return c.finish(restoreSuccessStatus, "")
}

// Login exchanges accessCode for a token and immediately obtains Home. The
// access code is neither retained nor included in any returned state or event.
func (c *Controller) Login(accessCode string) Snapshot {
	if !c.begin("Zugangscode wird geprüft …") {
		return c.cancelled()
	}
	if strings.TrimSpace(accessCode) == "" {
		return c.finish("Anmeldung erforderlich.", "Bitte gib deinen Zugangscode ein.")
	}
	token, err := c.portal.Token(c.ctx, accessCode)
	if err != nil {
		return c.finish("Anmeldung nicht abgeschlossen.", loginError(err))
	}
	var stored session.Session
	var saveErr error
	_, err = c.homeAndApply(token, func(home portal.Home) {
		stored = session.Session{Portal: c.portalAddress, Player: home.Player, Token: token}
		if saveErr = c.store.Save(stored); saveErr == nil {
			c.setHome(stored, home, false)
		}
	})
	if err != nil {
		if unauthorized(err) {
			return c.finish("Anmeldung nicht abgeschlossen.", "Die neue Sitzung wurde vom Portal nicht akzeptiert. Bitte versuche es erneut.")
		}
		return c.finish("Anmeldung nicht abgeschlossen.", portalError(err))
	}
	if saveErr != nil {
		return c.finish("Anmeldung nicht abgeschlossen.", "Die Anmeldung konnte nicht geschützt gespeichert werden. Bitte versuche es erneut.")
	}
	// Only an explicit sign-in resumes queued submissions. Restoring a
	// protected session, reading Home and polling must stay read-only.
	c.retryPendingReports()
	return c.finish("Angemeldet. Portaladresse, Spielername und Sitzungstoken sind geschützt gespeichert.", "")
}

// Logout removes the local token without revoking the portal session.
func (c *Controller) Logout() Snapshot {
	if !c.begin("Anmeldung wird entfernt …") {
		return c.cancelled()
	}
	if c.logoutBlocked(false) {
		return c.finish("Anmeldung bleibt aktiv.", "Beende zuerst die laufende Runde, die Beobachtung oder die Spielvorbereitung.")
	}
	c.closeRuntime()
	c.clearGameSeen()
	err := c.store.Clear()
	c.clearMemory()
	if err != nil {
		return c.finish("Abgemeldet.", "Die Sitzung ist in dieser App beendet, aber die lokale Sitzungsdatei konnte nicht entfernt werden.")
	}
	return c.finish("Abgemeldet. Das gespeicherte Sitzungstoken wurde entfernt.", "")
}

// Refresh reads Home without changing portal state.
func (c *Controller) Refresh() Snapshot {
	if !c.begin("Portalübersicht wird aktualisiert …") {
		return c.cancelled()
	}
	stored, restored, ok := c.session()
	if !ok {
		return c.finish("Anmeldung erforderlich.", "Bitte melde dich zuerst mit deinem Zugangscode an.")
	}
	_, err := c.accountHome(stored, restored)
	if err != nil {
		c.seriesHostOffers = nil
		if unauthorized(err) {
			return c.finishExpired("Die Sitzung ist abgelaufen oder ungültig. Bitte melde dich erneut an.")
		}
		return c.finish("Aktualisierung fehlgeschlagen; die bisherige Anzeige bleibt erhalten.", portalError(err))
	}
	c.refreshSeriesHostOffers(stored)
	return c.finish(fmt.Sprintf("Portalübersicht aktualisiert · %s", time.Now().Format("15:04:05")), "")
}

// ClaimHost claims a reserved match for this PC host and refreshes Home.
func (c *Controller) ClaimHost(matchID string) Snapshot {
	if !matchIDPattern.MatchString(matchID) {
		return c.localActionError("Host-Übernahme wird vorbereitet …", "Die Begegnungskennung ist ungültig.")
	}
	return c.mutate("Host-Übernahme wird bestätigt …", "Host-Übernahme bestätigt.", func(token string) error {
		_, err := c.portal.ClaimHost(c.ctx, token, matchID)
		return err
	})
}

// Decision confirms, disputes or cancels one match and refreshes Home.
func (c *Controller) Decision(id, action string) Snapshot {
	return c.decision(id, action, nil, nil)
}

func (c *Controller) decision(id, action string, shown *GuestReview, choice *cancelSelection) Snapshot {
	if !matchIDPattern.MatchString(id) {
		return c.localActionError("Entscheidung wird vorbereitet …", "Die Begegnungskennung ist ungültig.")
	}
	switch action {
	case portal.DecisionConfirm, portal.DecisionDispute, portal.DecisionCancel:
	default:
		return c.localActionError("Entscheidung wird vorbereitet …", "Die Entscheidung ist ungültig.")
	}
	if !c.beginAction("Entscheidung wird übertragen …") {
		return c.cancelled()
	}
	stored, restored, ok := c.session()
	if !ok {
		return c.finish("Anmeldung erforderlich.", "Bitte melde dich zuerst mit deinem Zugangscode an.")
	}
	const refresh = reviewRefresh
	if shown != nil && !c.activeAccountRevision(stored, shown.AccountRevision) ||
		choice != nil && !c.activeAccountRevision(stored, choice.revision) {
		return c.finish("Aktion nicht ausgeführt.", refresh)
	}
	card, valid := c.guestCard(stored, id)
	if !valid {
		return c.finish("Aktion nicht ausgeführt.", refresh)
	}
	if action == portal.DecisionCancel {
		if card.State == "confirmed" || card.State == "disputed" || card.State == "cancelled" {
			return c.finish("Aktion nicht ausgeführt.", refresh)
		}
		before, err := c.cancelMatch(stored, id, card, choice)
		if errors.Is(err, errGuestRefMissing) {
			return c.finish("Aktion nicht ausgeführt.", refresh)
		}
		var api *portal.APIError
		if errors.Is(err, errReservationTaken) || errors.As(err, &api) && (api.Status == http.StatusConflict || api.Status == http.StatusGone) {
			return c.changedReview(stored, restored, id, action, before)
		}
		return c.finishMutation(stored, restored, "Entscheidung übertragen.", err)
	}
	before := card
	if before.State == portal.StateReported && !before.reviewable(action) {
		return c.finish("Aktion nicht ausgeführt.", refresh)
	}
	card, readErr := c.guestReport(stored, id, before)
	if readErr != nil {
		if unauthorized(readErr) {
			return c.finishExpired("Die Sitzung ist abgelaufen oder ungültig. Bitte melde dich erneut an.")
		}
		return c.finish("Aktion nicht ausgeführt.", portalError(readErr))
	}
	if shown != nil && card.State == portal.StateReported && !shown.matches(card) ||
		before.State == portal.StateReported && (!card.reviewable(action) || !before.sameReports(card)) {
		return c.changedReview(stored, restored, id, action, reviewBaseline(before, card, shown))
	}
	if card.State == "confirmed" && action == portal.DecisionConfirm {
		return c.finish("Runde bestätigt", "")
	}
	if !card.reviewable(action) {
		return c.finish("Aktion nicht ausgeführt.", refresh)
	}
	_, writeErr := c.submitGuestDecision(c.ctx, stored, id, action, card.decisionRef)
	if errors.Is(writeErr, errGuestRefMissing) {
		return c.finish("Aktion nicht ausgeführt.", refresh)
	}
	if unauthorized(writeErr) {
		return c.finishExpired("Die Sitzung ist abgelaufen oder ungültig. Bitte melde dich erneut an.")
	}
	var api *portal.APIError
	if errors.As(writeErr, &api) && api.Status >= 400 && api.Status < 500 {
		if api.Status == http.StatusConflict || api.Status == http.StatusGone {
			return c.changedReview(stored, restored, id, action, reviewBaseline(before, card, shown))
		}
		return c.finish("Aktion nicht ausgeführt.", portalError(writeErr))
	}
	// The server may have committed the review before we lost its reply.
	// Read Home once for the same account. Never replay the decision.
	_, err := c.accountHome(stored, restored)
	if unauthorized(err) {
		return c.finishExpired("Die Aktion wurde gesendet. Die Sitzung ist danach abgelaufen; bitte melde dich erneut an.")
	}
	const missing = "Keine Quittung für die Entscheidung. Prüfe den Rundenstatus."
	if err != nil {
		c.holdReview(id)
		if writeErr != nil {
			return c.finish(missing, refresh)
		}
		return c.finish("Entscheidung übertragen.", refresh)
	}
	if writeErr != nil {
		// The network result does not display the generic portal page.
		// Bind the warning to this card until the next verified refresh.
		c.mu.Lock()
		for i := range c.matches {
			if c.matches[i].ID == id {
				c.matches[i].ReviewNotice = missing
			}
		}
		c.mu.Unlock()
		return c.finish("Übersicht aktualisiert.", missing)
	}
	return c.finish("Entscheidung übertragen. Übersicht aktualisiert.", "")
}

// StartSeek starts or renews the player's public search and refreshes Home.
func (c *Controller) StartSeek(mode, server, room string) Snapshot {
	request, err := validSeekRequest(mode, server, room)
	if err != nil {
		return c.localActionError("Suche wird gestartet …", err.Error())
	}
	if q, checked := c.currentOwnSeek(); checked {
		q.Mode, q.Server, q.Room, q.BestOf = request.Mode, request.Server, request.Room, 1
		return c.ChangeOwnSeek(q, false)
	}
	return c.mutate("Öffentliche Suche wird gestartet …", "Öffentliche Suche aktualisiert.", func(token string) error {
		_, err := c.portal.Seek(c.ctx, token, request)
		return err
	})
}

// StopSeek stops the player's public search and refreshes Home.
func (c *Controller) StopSeek() Snapshot {
	if q, checked := c.currentOwnSeek(); checked {
		return c.ChangeOwnSeek(q, true)
	}
	return c.mutate("Öffentliche Suche wird beendet …", "Öffentliche Suche beendet.", func(token string) error {
		_, err := c.portal.StopSeek(c.ctx, token)
		return err
	})
}

// AcceptSeek binds the confirmation to the displayed account and all search fields.
func (c *Controller) AcceptSeek(host string, expected SeekView, allowLegacy bool) Snapshot {
	if _, err := validSeekRequest(expected.Mode, expected.Server, expected.Room); err != nil ||
		host == "" || expected.Name == "" || strings.EqualFold(host, expected.Name) ||
		expected.Checked && (expected.AccountRevision == 0 || expected.BestOf != 1 && expected.BestOf != 3) ||
		!expected.Checked && !allowLegacy {
		return c.localActionError("Suche wird angenommen …", portal.ErrSeekChanged.Error())
	}
	var revision uint64
	var created MatchView
	reply := c.mutate("Öffentliche Suche wird angenommen …", "Suche angenommen. Du bist Gastgeber.", func(token string) error {
		view := c.Snapshot()
		if view.Auth.Player != host || view.Auth.SessionIssue != "" {
			return portal.ErrSeekChanged
		}
		found := false
		for _, current := range view.Seeking {
			if current.Player != expected.Player && !strings.EqualFold(current.Name, expected.Name) {
				continue
			}
			// Only an atomic acceptance can bind a player's explicit choice
			// when Home omitted the format. Never replace advertised terms.
			if current.Checked && current.BestOf == 0 {
				current.BestOf = expected.BestOf
			}
			if found || current != expected {
				return portal.ErrSeekChanged
			}
			found = true
		}
		if !found {
			return portal.ErrSeekChanged
		}
		offer := portal.Seek{
			Player: expected.Player, Name: expected.Name, Mode: expected.Mode, Server: expected.Server,
			Room: expected.Room, Renewed: expected.Renewed, Checked: expected.Checked, BestOf: expected.BestOf,
		}
		receipt, err := c.portal.AcceptSeekSelection(c.ctx, token, host, offer, allowLegacy)
		var api *portal.APIError
		if errors.As(err, &api) && (api.Status == http.StatusConflict || api.Status == http.StatusNotFound) {
			return portal.ErrSeekChanged
		}
		if err == nil && !slices.ContainsFunc(view.Matches, func(m MatchView) bool { return m.ID == receipt.ID }) {
			revision = view.Auth.AccountRevision
			created = MatchView{ID: receipt.ID, Role: portal.RoleHost, Host: host, Opponent: expected.Name,
				Mode: expected.Mode, Server: expected.Server, Room: expected.Room}
		}
		return err
	})
	return c.focusCreatedMatch(reply, revision, created)
}

// Only decorate the caller's copy after finish has published the ordinary
// snapshot. A receipt alone or a similar pairing in Home is not proof.
func (c *Controller) focusCreatedMatch(reply Snapshot, revision uint64, want MatchView) Snapshot {
	if reply.Error != "" || reply.Busy || !reply.Auth.SignedIn || reply.Auth.SessionIssue != "" ||
		revision == 0 || reply.Auth.AccountRevision != revision || !matchIDPattern.MatchString(want.ID) ||
		want.Host == "" || want.Opponent == "" || strings.EqualFold(want.Host, want.Opponent) {
		return reply
	}
	actor := want.Host
	if want.Role == portal.RoleGuest {
		actor = want.Opponent
	}
	if actor != reply.Auth.Player {
		return reply
	}
	found := false
	for _, m := range reply.Matches {
		if m.ID != want.ID {
			continue
		}
		expires, err := time.Parse(time.RFC3339Nano, m.Expires)
		// An invitation may have been typed in a different case. The
		// selected search, in contrast, already has the canonical names.
		if found || m.Tournament || m.Game == "" || m.Role != want.Role || m.Opponent != want.Opponent ||
			!strings.EqualFold(m.Host, want.Host) || want.Role == portal.RoleHost && m.Host != actor ||
			m.Mode != want.Mode || m.Server != want.Server || m.Room != want.Room ||
			(m.State != "reserved" && m.State != portal.StatePaired && m.State != portal.StateReported) ||
			err != nil || !expires.After(time.Now()) {
			return reply
		}
		found = true
	}
	// finish releases the command semaphore. A new command or a changed
	// account must not inherit this navigation hint, even under the same name.
	c.mu.RLock()
	defer c.mu.RUnlock()
	if found && c.revision == reply.Revision && c.accountRevision == revision && c.current != nil &&
		c.current.Player == actor && c.verifiedMatches[want.ID] && !c.sessionExpired && !c.pollPaused && c.ctx.Err() == nil {
		reply.FocusMatchID = want.ID
	}
	return reply
}

// OpenMatch validates a match UUID and asks the bridge to open exactly one URL
// on the configured portal. It never embeds a remote page in the WebView.
func (c *Controller) OpenMatch(matchID string, open func(string) error) Snapshot {
	if !c.beginAction("Begegnung wird im Browser geöffnet …") {
		return c.cancelled()
	}
	if !matchIDPattern.MatchString(matchID) {
		return c.finish("Browser nicht geöffnet.", "Die Begegnungskennung ist ungültig.")
	}
	if open == nil {
		return c.finish("Browser nicht geöffnet.", "Der Systembrowser ist noch nicht bereit.")
	}
	if err := open(c.portalAddress + "/matches/" + matchID); err != nil {
		return c.finish("Browser nicht geöffnet.", "Der Systembrowser konnte nicht geöffnet werden.")
	}
	return c.finish("Begegnung im Systembrowser geöffnet.", "")
}

func (c *Controller) localActionError(busy, message string) Snapshot {
	if !c.beginAction(busy) {
		return c.cancelled()
	}
	return c.finish("Aktion nicht ausgeführt.", message)
}

func (c *Controller) mutate(busy, success string, action func(string) error) Snapshot {
	if !c.beginAction(busy) {
		return c.cancelled()
	}
	stored, restored, ok := c.session()
	if !ok {
		return c.finish("Anmeldung erforderlich.", "Bitte melde dich zuerst mit deinem Zugangscode an.")
	}
	return c.finishMutation(stored, restored, success, action(stored.Token))
}

// finishMutation runs under the foreground command acquired by the caller.
func (c *Controller) finishMutation(stored session.Session, restored bool, success string, err error) Snapshot {
	if err != nil {
		if unauthorized(err) {
			return c.finishExpired("Die Sitzung ist abgelaufen oder ungültig. Bitte melde dich erneut an.")
		}
		return c.finish("Aktion fehlgeschlagen; die bisherige Anzeige bleibt erhalten.", portalError(err))
	}
	_, err = c.accountHome(stored, restored)
	if err != nil {
		if unauthorized(err) {
			return c.finishExpired("Die Aktion wurde gesendet. Die Sitzung ist danach abgelaufen; bitte melde dich erneut an.")
		}
		return c.finish(success+" Die Aktualisierung ist fehlgeschlagen; die bisherige Anzeige bleibt erhalten.", portalError(err))
	}
	return c.finish(success+" Übersicht aktualisiert.", "")
}

func (c *Controller) session() (session.Session, bool, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.current == nil || c.current.Token == "" {
		return session.Session{}, false, false
	}
	return *c.current, c.restored, true
}

func (c *Controller) finishExpired(message string) Snapshot {
	clearErr := c.store.Clear()
	c.clearSession(true)
	if clearErr != nil {
		message += " Die lokale Sitzungsdatei konnte nicht entfernt werden."
	}
	return c.finish("Anmeldung erforderlich.", message)
}

func homeLists(home portal.Home) ([]MatchView, []string, *SeekView, []SeekView, []HostView) {
	views := make([]MatchView, 0, len(home.Matches))
	for _, match := range home.Matches {
		views = append(views, matchView(match))
	}
	opponents := append([]string(nil), home.Opponents...)
	seeking := make([]SeekView, 0, len(home.Seeking))
	for _, seek := range home.Seeking {
		// Home includes the player's own public entry. Identity comparisons in
		// the portal are case-insensitive; OwnSeek is its only UI representation.
		if strings.EqualFold(seek.Name, home.Player) {
			continue
		}
		seeking = append(seeking, seekView(seek))
	}
	hosts := make([]HostView, 0, len(home.Hosts))
	for _, host := range home.Hosts {
		hosts = append(hosts, HostView{
			ID: host.ID, Android: host.Android, Server: host.Server, Room: host.Room,
			Game: host.Game, Until: host.Until.Format(time.RFC3339Nano),
		})
	}
	var ownSeek *SeekView
	if home.OwnSeek != nil {
		view := seekView(*home.OwnSeek)
		ownSeek = &view
	}
	return views, opponents, ownSeek, seeking, hosts
}

// The portal issues a fresh UUID for each match. Keep proof for the
// lifetime of this session, including after a row leaves the recent list.
func (c *Controller) recordMatchesLocked(matches []MatchView) {
	if c.current == nil {
		return
	}
	if c.verifiedMatches == nil {
		c.verifiedMatches = make(map[string]bool)
		c.seriesRounds = nil
	}
	counts := make(map[string]int, len(matches))
	for _, m := range matches {
		counts[m.ID]++
	}
	for _, m := range matches {
		own := m.Role == portal.RoleHost && strings.EqualFold(m.Host, c.current.Player) ||
			m.Role == portal.RoleGuest && strings.EqualFold(m.Opponent, c.current.Player)
		if counts[m.ID] != 1 || !matchIDPattern.MatchString(m.ID) || !own || strings.EqualFold(m.Host, m.Opponent) {
			if c.verifiedMatches[m.ID] {
				c.accountRevision++
				c.seriesRounds = nil
			}
			delete(c.verifiedMatches, m.ID)
		} else {
			c.verifiedMatches[m.ID] = true
			if m.Role == portal.RoleGuest && m.decisionRef != "" {
				c.requireGuestRefLocked(m.ID)
			}
		}
		if link, exists := c.seriesRounds[m.ID]; exists && !link.matches(m) {
			delete(c.seriesRounds, m.ID)
		}
	}
	for id := range c.seriesRounds {
		if counts[id] != 1 {
			delete(c.seriesRounds, id)
		}
	}
}

func (c *Controller) setHome(stored session.Session, home portal.Home, restored bool) {
	views, opponents, ownSeek, seeking, hosts := homeLists(home)
	c.loadInvitations(home.Player, stored.Token, views)
	stored.Player = home.Player
	c.mu.Lock()
	if c.pollPaused {
		// A rejected session must prove its matches anew before a delayed
		// report can resume, even if the manual check returns the same token.
		c.verifiedMatches = nil
	}
	c.pollPaused = false
	c.sessionExpired = false
	c.pollAfter = time.Now().Add(homePollInterval)
	c.revision++
	if c.current == nil || *c.current != stored {
		c.accountRevision++
		c.verifiedMatches = nil
		c.guestRefRequired = nil
		c.ownSeekChecked = false
		c.resumeOffers = nil
		c.seriesHostOffers = nil
		c.interruptOffer = nil
	}
	c.current = &stored
	c.recordMatchesLocked(views)
	c.clearFinishedObservationLocked()
	c.homePending = false
	c.decisionChecks = nil
	c.matches = views
	c.opponents = opponents
	c.setOwnSeekLocked(ownSeek, home.OwnSeekRevision)
	c.seeking = seeking
	c.hosts = hosts
	c.restored = restored
	c.mu.Unlock()
	c.pruneGameSeen(home.Player)
}

func seekView(seek portal.Seek) SeekView {
	return SeekView{
		Player: seek.Player, Name: seek.Name, Mode: seek.Mode, Server: seek.Server,
		Room: seek.Room, Renewed: seek.Renewed, Checked: seek.Checked, BestOf: seek.BestOf,
	}
}

func (c *Controller) setRestoredSession(stored session.Session) {
	c.mu.Lock()
	c.revision++
	c.accountRevision++
	c.pollPaused, c.sessionExpired = false, false
	if c.current == nil || *c.current != stored {
		c.guestRefRequired = nil
	}
	c.current = &stored
	c.clearHomeLocked()
	c.clearFinishedObservationLocked()
	c.homePending = true
	c.restored = true
	c.mu.Unlock()
	// Only an explicit sign-in resumes pending submissions.
}

func (c *Controller) clearMemory() {
	c.clearSession(false)
}

func (c *Controller) clearSession(expired bool) {
	c.mu.Lock()
	c.revision++
	c.accountRevision++
	c.pollPaused, c.sessionExpired = false, expired
	c.current = nil
	c.guestRefRequired = nil
	c.clearFinishedObservationLocked()
	c.clearHomeLocked()
	c.restored = false
	c.mu.Unlock()
}

func (c *Controller) clearHomeLocked() {
	c.homePending = false
	c.seriesHostOffers = nil
	c.resumeOffers = nil
	c.interruptOffer = nil
	c.verifiedMatches = nil
	c.seriesRounds = nil
	c.decisionChecks = nil
	c.matches = make([]MatchView, 0)
	c.opponents = make([]string, 0)
	c.ownSeek = nil
	c.ownSeekRevision = ""
	c.ownSeekChecked = false
	c.seeking = make([]SeekView, 0)
	c.hosts = make([]HostView, 0)
}

func matchView(match portal.Match) MatchView {
	role := match.Role
	switch role {
	case portal.RoleGuest:
		role = "Gast"
	case portal.RoleHost:
		role = "Gastgeber"
	case "":
		role = "Unbekannt"
	}
	actions := make([]string, 0, len(match.Actions))
	for _, action := range match.Actions {
		switch action {
		case "claim-host", "observe", "host-presence", portal.DecisionConfirm, portal.DecisionDispute, portal.DecisionCancel:
			actions = append(actions, action)
		}
	}
	hostUntil := ""
	if match.HostUntil != nil {
		hostUntil = match.HostUntil.Format(time.RFC3339Nano)
	}
	hostState := ""
	if match.HostState != nil {
		hostState = *match.HostState
	}
	return MatchView{
		decisionRef: match.DecisionRef,
		Friendly:    match.Friendly && !match.Tournament,
		ID:          match.ID, Game: match.Game, Mode: match.Mode, State: match.State, Tournament: match.Tournament,
		StateText: portal.StateText(match.State), Server: match.Server, ServerText: portal.ServerText(match.Server),
		Room: match.Room, Role: match.Role, RoleText: role, Opponent: match.Opponent, Host: match.Host,
		Winner: cloneString(match.Winner), Seconds: cloneInt(match.Seconds),
		PCWinner: cloneString(match.PCWinner), PCSeconds: cloneInt(match.PCSeconds),
		Result: resultText(match), HostReport: reportText(match.Winner, match.Seconds), PCReport: reportText(match.PCWinner, match.PCSeconds),
		Expires: match.Expires.Format(time.RFC3339Nano), AppPaired: match.AppPaired,
		HostState: hostState, HostStateText: hostStateText(hostState), HostUntil: hostUntil,
		Actions: actions, ActionNeeded: len(actions) != 0,
	}
}

func resultText(match portal.Match) string {
	if match.Winner != nil {
		return reportText(match.Winner, match.Seconds)
	}
	if match.PCWinner != nil {
		return "PC-Meldung: " + reportText(match.PCWinner, match.PCSeconds)
	}
	return "Noch kein Ergebnis"
}

func reportText(winner *string, seconds *int) string {
	if winner == nil {
		return "Noch keine Meldung"
	}
	var result string
	switch *winner {
	case "pc":
		result = "Gast gewinnt"
	case "android":
		result = "Gastgeber gewinnt"
	case "draw":
		result = "Remis"
	default:
		result = "Ergebnis gemeldet"
	}
	if seconds != nil {
		result += fmt.Sprintf(" · %d s", *seconds)
	}
	return result
}

func hostStateText(state string) string {
	switch state {
	case portal.PresenceWaiting:
		return "Wartet im Spiel"
	case portal.PresencePlaying:
		return "Spiel läuft"
	case portal.PresenceClosed:
		return "Beendet"
	case "":
		return "Kein Hoststatus"
	default:
		return state
	}
}

func validMatchRequest(opponent, mode, server, room string) (portal.MatchRequest, error) {
	request := portal.MatchRequest{Opponent: strings.TrimSpace(opponent), Mode: mode, Server: server, Room: strings.TrimSpace(room)}
	if request.Opponent == "" {
		return portal.MatchRequest{}, errors.New("Bitte wähle oder gib einen Gegner ein.")
	}
	seek, err := validSeekRequest(mode, server, room)
	if err != nil {
		return portal.MatchRequest{}, err
	}
	request.Mode, request.Server, request.Room = seek.Mode, seek.Server, seek.Room
	return request, nil
}

func validSeekRequest(mode, server, room string) (portal.SeekRequest, error) {
	request := portal.SeekRequest{Mode: mode, Server: server, Room: strings.TrimSpace(room)}
	if request.Mode != "bng" && request.Mode != "roper" {
		return portal.SeekRequest{}, errors.New("Bitte wähle einen gültigen Spielmodus.")
	}
	if request.Server != "FRAG_NET" && request.Server != "NETWORKS_333" {
		return portal.SeekRequest{}, errors.New("Bitte wähle einen gültigen Server.")
	}
	if request.Room == "" {
		return portal.SeekRequest{}, errors.New("Bitte gib einen Raum ein.")
	}
	return request, nil
}

func unauthorized(err error) bool {
	var api *portal.APIError
	return errors.As(err, &api) && api.Status == http.StatusUnauthorized
}

func loginError(err error) string {
	if unauthorized(err) {
		return "Der Zugangscode wurde nicht angenommen."
	}
	return portalError(err)
}

// portalError deliberately maps errors to fixed German messages. Even a broken
// adapter cannot echo an access code or token into a Snapshot or event.
func portalError(err error) string {
	switch {
	case errors.Is(err, portal.ErrInterruptChanged):
		return portal.ErrInterruptChanged.Error()
	case errors.Is(err, portal.ErrSeekChanged):
		return portal.ErrSeekChanged.Error()
	case errors.Is(err, portal.ErrNetwork), errors.Is(err, context.DeadlineExceeded):
		return "Das Portal ist nicht erreichbar. Bitte prüfe deine Verbindung und versuche es erneut."
	case errors.Is(err, context.Canceled):
		return "Der Vorgang wurde abgebrochen."
	case errors.Is(err, portal.ErrProtocol):
		return "Das Portal hat unerwartet geantwortet. Bitte versuche es später erneut."
	}
	var api *portal.APIError
	if errors.As(err, &api) {
		if api.Status == http.StatusTooManyRequests && api.RetryAfter > 0 {
			return fmt.Sprintf("Das Portal begrenzt die Anfragen. Bitte warte noch %d Sekunden.", waitSeconds(api.RetryAfter))
		}
		return fmt.Sprintf("Das Portal hat die Anfrage abgelehnt (Status %d).", api.Status)
	}
	return "Der Vorgang ist fehlgeschlagen. Bitte versuche es erneut."
}
