package clientapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"bngpilot/pc-helper/internal/launcher"
	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/report"
	"bngpilot/pc-helper/internal/runtimecfg"
	"bngpilot/pc-helper/internal/w2file"
	"bngpilot/pc-helper/internal/watch"
)

const (
	ObservationArmed       = "armed"
	ObservationRunning     = "running"
	ObservationGame        = "game"
	ObservationCaptured    = "captured"
	ObservationFailed      = "failed"
	ObservationWaitingExit = "waiting-exit"
	ObservationClosed      = "closed"
)

// RuntimeOptions wires the real game runtime in production and deterministic
// fakes in tests. StateDir intentionally doubles as the opt-in: older embedders
// without game support keep their existing controller behavior.
type RuntimeOptions struct {
	StateDir          string
	Processes         watch.ProcessLister
	WatchOptions      watch.Options
	RunWatch          func(context.Context, string, watch.ProcessLister, watch.Options) (watch.Round, error)
	WaitForExit       func(context.Context, watch.Process, watch.ProcessLister, watch.Options) error
	NewLauncher       func(string) launcher.Launcher
	HeartbeatInterval time.Duration
	DeliverAttempts   int
	DeliverBackoff    []time.Duration
	DeliverSleep      func(context.Context, time.Duration) error
	Now               func() time.Time
}

// RuntimeConfigView is safe for the frontend: these are the two editable local
// paths, never credentials or session material.
type RuntimeConfigView struct {
	Available   bool   `json:"available"`
	WrapperPath string `json:"wrapperPath"`
	GameFolder  string `json:"gameFolder"`
}

// ObservationEventView is a sanitized timeline entry. Raw watcher and portal
// errors never cross the frontend boundary.
type ObservationEventView struct {
	State string `json:"state"`
	Text  string `json:"text"`
	At    string `json:"at"`
}

// ReportView describes durable delivery without the ledger's free-text portal
// error, which is deliberately kept away from snapshots and events.
type ReportView struct {
	MatchID    string `json:"matchId"`
	GuestGame  string `json:"guestGame,omitempty"`
	Winner     string `json:"winner"`
	Seconds    int    `json:"seconds"`
	State      string `json:"state"`
	Attempts   int    `json:"attempts"`
	HTTPStatus int    `json:"httpStatus"`
	Receipt    string `json:"receipt"`
	StatusText string `json:"statusText"`
	RetryAt    string `json:"retryAt,omitempty"`
}

// ObservationView is the current or most recent observation. Active remains
// true in waiting-exit, so no second match can be armed against the old game.
type ObservationView struct {
	Active    bool                   `json:"active"`
	MatchID   string                 `json:"matchId"`
	Game      string                 `json:"game"`
	State     string                 `json:"state"`
	StateText string                 `json:"stateText"`
	CanCancel bool                   `json:"canCancel"`
	Timeline  []ObservationEventView `json:"timeline"`
	Result    string                 `json:"result"`
	Error     string                 `json:"error"`
	Report    *ReportView            `json:"report"`
}

type activeObservation struct {
	armResult       chan error
	launched        <-chan watch.Launch
	integrated      bool
	generation      uint64
	match           MatchView
	account         string
	ctx             context.Context
	cancel          context.CancelFunc
	presenceGen     uint64
	held            bool
	cancelRequested bool
	exitUncertain   bool
	gameSeen        bool
}

type hostPresence struct {
	lease         string
	guestPresent  bool
	integrated    bool
	manualStarted bool // Roper runs without an automatic result observer.
	generation    uint64
	matchID       string
	account       string
	state         string
	cancel        context.CancelFunc
	closing       bool
	ready         bool
	playAttempted bool
}

type runtimeState struct {
	enabled        bool
	configPath     string
	processes      watch.ProcessLister
	watchOptions   watch.Options
	runWatch       func(context.Context, string, watch.ProcessLister, watch.Options) (watch.Round, error)
	waitForExit    func(context.Context, watch.Process, watch.ProcessLister, watch.Options) error
	newLauncher    func(string) launcher.Launcher
	heartbeat      time.Duration
	deliverTries   int
	deliverBackoff []time.Duration
	deliverSleep   func(context.Context, time.Duration) error
	now            func() time.Time
	ledger         *report.Ledger
	processLock    *report.ProcessLock

	transition  sync.Mutex
	handoff     sync.Mutex      // final game launch and interruption submission are mutually exclusive
	lobbyOpen   bool            // excludes the classic wrapper while logged into the integrated menu
	wrapperDone <-chan struct{} // protected by transition, independent of match observation
	mu          sync.Mutex
	networkPair string // portal pairing, including guests without an automatic watcher
	generation  uint64
	observation *activeObservation
	presence    *hostPresence
	gameSeen    map[string]string

	presenceCall  sync.Mutex
	observationWG sync.WaitGroup
	presenceWG    sync.WaitGroup

	reportMu      sync.Mutex
	reportWake    chan struct{}
	reportQueued  map[string]time.Time
	reportRunning map[string]bool
	workerWG      sync.WaitGroup
}

func (c *Controller) initRuntime(opts RuntimeOptions) error {
	c.config = RuntimeConfigView{}
	c.reports = make(map[string]report.Entry)
	c.runtime.gameSeen = make(map[string]string)
	c.observation = nil
	if strings.TrimSpace(opts.StateDir) == "" {
		return nil
	}
	c.runtime.enabled = true
	c.runtime.configPath = filepath.Join(opts.StateDir, "desktop.json")
	c.runtime.processes = opts.Processes
	if c.runtime.processes == nil {
		c.runtime.processes = watch.NewProcessLister()
	}
	c.runtime.watchOptions = opts.WatchOptions
	c.runtime.runWatch = opts.RunWatch
	if c.runtime.runWatch == nil {
		c.runtime.runWatch = watch.Run
	}
	c.runtime.waitForExit = opts.WaitForExit
	if c.runtime.waitForExit == nil {
		c.runtime.waitForExit = watch.WaitForExit
	}
	c.runtime.newLauncher = opts.NewLauncher
	if c.runtime.newLauncher == nil {
		c.runtime.newLauncher = launcher.New
	}
	c.runtime.heartbeat = opts.HeartbeatInterval
	if c.runtime.heartbeat <= 0 {
		c.runtime.heartbeat = 30 * time.Second
	}
	c.runtime.deliverTries = opts.DeliverAttempts
	if c.runtime.deliverTries <= 0 {
		c.runtime.deliverTries = 1
	}
	c.runtime.deliverBackoff = opts.DeliverBackoff
	c.runtime.deliverSleep = opts.DeliverSleep
	c.runtime.now = opts.Now
	if c.runtime.now == nil {
		c.runtime.now = time.Now
	}
	c.runtime.reportWake = make(chan struct{}, 1)
	c.runtime.reportQueued = make(map[string]time.Time)
	c.runtime.reportRunning = make(map[string]bool)

	processLock, err := report.AcquireProcessLock(filepath.Join(opts.StateDir, "reports.lock"))
	if err != nil {
		return err
	}
	c.runtime.processLock = processLock
	config, err := runtimecfg.Load(c.runtime.configPath)
	if err != nil {
		_ = processLock.Close()
		return err
	}
	ledger, err := report.Open(filepath.Join(opts.StateDir, "reports.json"))
	if err != nil {
		_ = processLock.Close()
		return errors.New("Die gespeicherten Ergebnismeldungen konnten nicht geöffnet werden.")
	}
	c.runtime.ledger = ledger
	c.mu.Lock()
	c.config = RuntimeConfigView{Available: true, WrapperPath: config.WrapperPath, GameFolder: config.GameFolder}
	for _, entry := range ledger.All() {
		c.reports[entry.MatchID] = entry
	}
	c.mu.Unlock()
	c.runtime.workerWG.Add(1)
	go c.reportWorker()
	return nil
}

func reportView(entry report.Entry) ReportView {
	view := ReportView{
		MatchID: entry.MatchID, Winner: entry.Winner, Seconds: entry.Seconds,
		State: string(entry.State), Attempts: entry.Attempts, HTTPStatus: entry.HTTPStatus,
	}
	switch entry.State {
	case report.Accepted:
		view.Receipt = entry.Receipt
		view.StatusText = fmt.Sprintf("Vom Portal angenommen · %d Versuch(e)", entry.Attempts)
		if entry.Receipt == report.HostDisputed {
			view.StatusText = "Host-Meldung im Portal gespeichert · Der Gast hat widersprochen. Keine Wertung."
		}
	case report.Rejected:
		view.StatusText = fmt.Sprintf("Vom Portal endgültig abgelehnt (Status %d) · Browserweg verwenden", entry.HTTPStatus)
	default:
		view.StatusText = fmt.Sprintf("Meldung gespeichert, Übertragung ausstehend · %d Versuch(e)", entry.Attempts)
		if !entry.RetryAt.IsZero() {
			view.RetryAt = entry.RetryAt.UTC().Format(time.RFC3339Nano)
		}
		switch entry.HTTPStatus {
		case http.StatusUnauthorized:
			// The ledger survives re-login. Only a live response checked
			// against the current token can request a new login via Auth.
			view.HTTPStatus = 0
		case http.StatusConflict:
			view.StatusText = "Portal meldet einen Konflikt (409). Aktualisiere die Begegnungen zur Prüfung."
		}
	}
	return view
}

func cloneReport(view *ReportView) *ReportView {
	if view == nil {
		return nil
	}
	copy := *view
	return &copy
}

func cloneObservation(observation *ObservationView) *ObservationView {
	if observation == nil {
		return nil
	}
	copy := *observation
	copy.Timeline = append([]ObservationEventView(nil), observation.Timeline...)
	if copy.Timeline == nil {
		copy.Timeline = make([]ObservationEventView, 0)
	}
	copy.Report = cloneReport(observation.Report)
	return &copy
}

func (c *Controller) reportViewsLocked() []ReportView {
	entries := make([]report.Entry, 0, len(c.reports))
	for _, entry := range c.reports {
		active := c.observation != nil && c.observation.Active && c.observation.MatchID == entry.MatchID &&
			entry.ForAccount(c.observationOwner) && entry.State == report.Pending
		if entry.Portal != c.portalAddress || entry.Account == "" || (c.current == nil && !active) ||
			(c.current != nil && (!entry.ForAccount(c.current.Player) || !c.verifiedMatches[entry.MatchID])) {
			continue
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].CapturedAt.Equal(entries[j].CapturedAt) {
			return entries[i].MatchID < entries[j].MatchID
		}
		return entries[i].CapturedAt.Before(entries[j].CapturedAt)
	})
	views := make([]ReportView, 0, len(entries))
	for _, entry := range entries {
		if c.current == nil {
			views = append(views, ReportView{State: string(entry.State), StatusText: "Meldung gespeichert. Melde dich erneut an."})
			continue
		}
		view := reportView(entry)
		view.GuestGame = c.guestReportGameLocked(entry)
		views = append(views, view)
	}
	return views
}

// reportViewsLocked has verified the portal, account and match UUID. That
// proof can outlive the Home row. Only a single current card can establish
// the guest role for a local comparison, even after restarting the client.
func (c *Controller) guestReportGameLocked(entry report.Entry) string {
	if c.sessionExpired || c.pollPaused || c.current.Token == "" || c.current.Portal != c.portalAddress ||
		entry.CapturedAt.IsZero() || strings.TrimSpace(entry.Game) == "" ||
		!inviteName.MatchString(c.current.Player) || !inviteName.MatchString(entry.Account) {
		return ""
	}
	// Host receipts and unknown receipt types cannot prove a guest report.
	if (entry.State == report.Accepted && entry.Receipt != "pc-reported") ||
		(entry.State != report.Accepted && entry.Receipt != "") {
		return ""
	}
	var game string
	for i := range c.matches {
		m := &c.matches[i]
		if m.ID != entry.MatchID {
			continue
		}
		if game != "" || m.Mode != "bng" || m.Role != portal.RoleGuest || m.Game != entry.Game ||
			!inviteName.MatchString(m.Opponent) || strings.Trim(m.Opponent, ".") == "" ||
			!entry.ForAccount(m.Opponent) || !validTitleOpponent(m.Opponent, m.Host) {
			return ""
		}
		game = m.Game
	}
	return game
}

func (c *Controller) retryPendingReports() {
	if !c.runtime.enabled {
		return
	}
	if _, _, ok := c.session(); !ok {
		return
	}
	for _, entry := range c.runtime.ledger.Pending(c.portalAddress) {
		c.queueReport(entry.MatchID)
	}
}

func (c *Controller) queueReport(matchID string) {
	if !c.runtime.enabled {
		return
	}
	entry, ok := c.runtime.ledger.Entry(matchID)
	if !ok {
		return
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	c.queueReportLocked(entry)
}

// Requires c.mu. The worker checks the ledger and session again at delivery.
func (c *Controller) queueReportLocked(entry report.Entry) {
	if !c.runtime.enabled || !c.belongsToSessionLocked(entry) {
		return
	}
	matchID := entry.MatchID
	c.runtime.reportMu.Lock()
	if _, queued := c.runtime.reportQueued[matchID]; !queued && !c.runtime.reportRunning[matchID] {
		c.runtime.reportQueued[matchID] = entry.RetryAt
		select {
		case c.runtime.reportWake <- struct{}{}:
		default:
		}
	}
	c.runtime.reportMu.Unlock()
}

func (c *Controller) belongsToSessionLocked(entry report.Entry) bool {
	return entry.State == report.Pending && entry.Portal == c.portalAddress &&
		!c.pollPaused && !c.sessionExpired && c.current != nil && c.current.Token != "" &&
		entry.Account != "" && entry.ForAccount(c.current.Player) && c.verifiedMatches[entry.MatchID]
}

type deliveryClient struct {
	address      string
	portal       Portal
	stillCurrent func() bool
	// One instance per synchronous delivery. A persisted 401 belongs to
	// an earlier attempt and must never invalidate the current login.
	unauthorized bool
}

func (d *deliveryClient) Portal() string { return d.address }
func (d *deliveryClient) PCReport(ctx context.Context, token, matchID string, value w2file.Report) (portal.Receipt, error) {
	// The ledger write and UI notification may have taken place while
	// the background account check was receiving a refusal.
	if !d.stillCurrent() {
		return portal.Receipt{}, report.ErrPending
	}
	receipt, err := d.portal.PCReport(ctx, token, matchID, value)
	d.unauthorized = unauthorized(err)
	return receipt, err
}

func (d *deliveryClient) conflictHome(ctx context.Context, token string) (portal.Home, error) {
	home, err := d.portal.Home(ctx, token)
	d.unauthorized = unauthorized(err)
	return home, err
}

// A deferred report must not occupy the sender while another match is due.
// One wake-up covers the earliest deadline, even after repeated Home refreshes.
func (c *Controller) nextReport() string {
	for {
		if c.ctx.Err() != nil {
			return ""
		}
		now := c.runtime.now()
		var next time.Time
		c.runtime.reportMu.Lock()
		for id, due := range c.runtime.reportQueued {
			if !due.After(now) {
				delete(c.runtime.reportQueued, id)
				c.runtime.reportRunning[id] = true
				c.runtime.reportMu.Unlock()
				return id
			}
			if next.IsZero() || due.Before(next) {
				next = due
			}
		}
		c.runtime.reportMu.Unlock()
		var timer *time.Timer
		var due <-chan time.Time
		if !next.IsZero() {
			timer = time.NewTimer(next.Sub(now))
			due = timer.C
		}
		select {
		case <-c.ctx.Done():
		case <-c.runtime.reportWake:
		case <-due:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

func (c *Controller) reportWorker() {
	defer c.runtime.workerWG.Done()
	for {
		matchID := c.nextReport()
		if matchID == "" {
			return
		}
		entry, exists := c.runtime.ledger.Entry(matchID)
		stored, _, ok := c.session()
		blocked := !ok || !exists
		client := &deliveryClient{address: c.portalAddress, portal: c.portal, stillCurrent: func() bool {
			c.mu.RLock()
			defer c.mu.RUnlock()
			if !c.belongsToSessionLocked(entry) || *c.current != stored {
				blocked = true
			}
			return !blocked
		}}
		deferred := false
		if client.stillCurrent() {
			deliverer := report.Deliverer{
				Account:      stored.Player,
				ConflictHome: client.conflictHome,
				StillCurrent: client.stillCurrent,
				Client:       client, Ledger: c.runtime.ledger,
				Attempts: c.runtime.deliverTries, Backoff: c.runtime.deliverBackoff, Sleep: c.runtime.deliverSleep,
				Now: c.runtime.now, Notify: c.reportProgress,
			}
			result, err := deliverer.Deliver(c.ctx, matchID, stored.Token)
			deferred = errors.Is(err, report.ErrPending) && !result.RetryAt.IsZero()
		}
		c.runtime.reportMu.Lock()
		delete(c.runtime.reportRunning, matchID)
		c.runtime.reportMu.Unlock()
		if client.unauthorized {
			// Finish expiring this token before the next queued delivery.
			// A delayed refusal must not retry using a replacement login.
			c.expireRuntimeSessionNow(stored.Token)
			continue
		}
		// A login or manual verification while this ID was marked running
		// could not queue it. A still unverified session fails queueReport.
		if current, _, valid := c.session(); valid && (blocked || deferred || current.Token != stored.Token) {
			c.queueReport(matchID)
		}
	}
}

func (c *Controller) reportProgress(entry report.Entry, _ string) {
	c.mu.Lock()
	c.revision++
	c.reports[entry.MatchID] = entry
	if entry.Account != "" && (c.current == nil || !entry.ForAccount(c.current.Player) || !c.verifiedMatches[entry.MatchID]) {
		c.mu.Unlock()
		return
	}
	view := reportView(entry)
	if c.observation != nil && c.observation.MatchID == entry.MatchID {
		c.observation.Report = cloneReport(&view)
	}
	if !c.busy {
		c.status = view.StatusText
	}
	c.mu.Unlock()
	c.publish()
}

// SetRuntimeConfig validates and persists the two non-secret local paths.
func (c *Controller) SetRuntimeConfig(wrapperPath, gameFolder string) Snapshot {
	if !c.beginAction("Spielkonfiguration wird gespeichert …") {
		return c.cancelled()
	}
	if !c.runtime.enabled {
		return c.finish("Konfiguration nicht gespeichert.", "Der gemeinsame Zustandsordner ist nicht konfiguriert.")
	}
	wrapperPath = strings.TrimSpace(wrapperPath)
	gameFolder = filepath.Clean(strings.TrimSpace(gameFolder))
	// A previously saved classic launcher may have been moved. Revalidate
	// it only when edited or launched, independently of game folder changes.
	c.mu.RLock()
	priorWrapper := c.config.WrapperPath
	c.mu.RUnlock()
	if wrapperPath != "" && wrapperPath != priorWrapper {
		if err := runtimecfg.ValidateWrapper(wrapperPath); err != nil {
			return c.finish("Konfiguration nicht gespeichert.", err.Error())
		}
	}
	if gameFolder != "." && gameFolder != "" {
		if err := c.checkInstallationPath(gameFolder); err != nil {
			return c.finish("Konfiguration nicht gespeichert.", err.Error())
		}
		if err := watch.ValidateFolder(gameFolder); err != nil {
			return c.finish("Spielordner nicht gespeichert.", "Der Ordner enthält kein lesbares DATA/GAME.DAT.")
		}
	} else {
		gameFolder = ""
	}
	c.runtime.mu.Lock()
	active := c.runtime.observation != nil
	c.runtime.mu.Unlock()
	if active {
		return c.finish("Konfiguration nicht geändert.", "Beende zuerst die aktive Beobachtung.")
	}
	config := runtimecfg.Config{WrapperPath: wrapperPath, GameFolder: gameFolder}
	if err := runtimecfg.Save(c.runtime.configPath, config); err != nil {
		return c.finish("Konfiguration nicht gespeichert.", err.Error())
	}
	c.mu.Lock()
	c.revision++
	c.config = RuntimeConfigView{Available: true, WrapperPath: wrapperPath, GameFolder: gameFolder}
	c.mu.Unlock()
	return c.finish("Spielkonfiguration gespeichert. Pfade werden vor jeder Verwendung erneut geprüft.", "")
}

// DetectGameFolder accepts exactly one identifiable process with a revealed
// executable path. Empty paths, missing creation times and multiple processes
// are all ambiguous and never guessed.
func (c *Controller) DetectGameFolder() Snapshot {
	if !c.beginAction("Spielordner wird eindeutig erkannt …") {
		return c.cancelled()
	}
	if !c.runtime.enabled {
		return c.finish("Spielordner nicht erkannt.", "Der gemeinsame Zustandsordner ist nicht konfiguriert.")
	}
	folder, err := c.detectGameFolder(c.ctx)
	if err != nil {
		return c.finish("Spielordner nicht erkannt.", err.Error())
	}
	c.mu.Lock()
	config := runtimecfg.Config{WrapperPath: c.config.WrapperPath, GameFolder: folder}
	c.mu.Unlock()
	if err := runtimecfg.Save(c.runtime.configPath, config); err != nil {
		return c.finish("Spielordner nicht gespeichert.", err.Error())
	}
	c.mu.Lock()
	c.revision++
	c.config.GameFolder = folder
	c.config.Available = true
	c.mu.Unlock()
	return c.finish("Spielordner eindeutig erkannt und gespeichert.", "")
}

func (c *Controller) detectGameFolder(ctx context.Context) (string, error) {
	processes, err := c.runtime.processes.Running(ctx)
	if err != nil {
		return "", errors.New("Die Worms-2-Prozesse konnten nicht abgefragt werden.")
	}
	if len(processes) != 1 {
		return "", errors.New("Der Spielordner ist nur bei genau einem laufenden worms2.exe eindeutig erkennbar.")
	}
	process := processes[0]
	if process.PID <= 0 || strings.TrimSpace(process.Started) == "" || strings.TrimSpace(process.Path) == "" {
		return "", errors.New("Windows liefert keinen eindeutigen Prozess mit Startzeit und Programmpfad.")
	}
	folder := filepath.Dir(process.Path)
	if err := c.checkInstallationPath(folder); err != nil {
		return "", err
	}
	if err := watch.ValidateFolder(folder); err != nil {
		return "", errors.New("Der erkannte Prozesspfad enthält kein gültiges DATA/GAME.DAT.")
	}
	return folder, nil
}

// StartGame performs the process check and launcher call under one transition
// lock. The launcher itself starts an independent process and never waits for
// the wrapper, whose exit is not the game exit.
func (c *Controller) StartGame() Snapshot {
	if !c.beginAction("Online-Wrapper wird gestartet …") {
		return c.cancelled()
	}
	if !c.runtime.enabled {
		return c.finish("Spiel nicht gestartet.", "Der gemeinsame Zustandsordner ist nicht konfiguriert.")
	}
	c.runtime.transition.Lock()
	defer c.runtime.transition.Unlock()
	if c.runtime.lobbyOpen {
		return c.finish("Spiel nicht gestartet.", "Trenne zuerst die Verbindung im Netzwerkmenü.")
	}
	c.runtime.mu.Lock()
	if c.runtime.observation != nil {
		c.runtime.mu.Unlock()
		return c.finish("Spiel nicht gestartet.", "Die aktuelle Rundenbeobachtung ist noch aktiv.")
	}
	c.runtime.mu.Unlock()
	if c.runtime.wrapperDone != nil {
		select {
		case <-c.runtime.wrapperDone:
			c.runtime.wrapperDone = nil
		default:
			return c.finish("Spiel nicht gestartet.", "Der Online-Wrapper läuft noch. Schließe Worms 2 einschließlich des Hauptmenüs und warte, bis der Wrapper beendet ist.")
		}
	}
	c.mu.RLock()
	wrapper := c.config.WrapperPath
	c.mu.RUnlock()
	if err := runtimecfg.ValidateWrapper(wrapper); err != nil {
		return c.finish("Spiel nicht gestartet.", err.Error())
	}
	processes, err := c.runtime.processes.Running(c.ctx)
	if err != nil {
		return c.finish("Spiel nicht gestartet.", "Die Worms-2-Prozesse konnten nicht geprüft werden.")
	}
	if len(processes) != 0 {
		return c.finish("Spiel nicht gestartet.", "worms2.exe läuft bereits. Starte keinen zweiten Online-Wrapper.")
	}
	done, err := c.runtime.newLauncher(wrapper).Start(c.ctx)
	if err != nil {
		return c.finish("Spiel nicht gestartet.", "Der konfigurierte Online-Wrapper konnte nicht gestartet werden. Ein manueller Start bleibt möglich.")
	}
	c.runtime.wrapperDone = done
	return c.finish("Online-Wrapper gestartet. Nach dem Schließen von Worms 2 und dem Ende des Wrappers kannst du hier erneut starten.", "")
}

var errReportSlot = errors.New("Für diese Begegnung ist keine neue Ergebnismeldung möglich. Prüfe sie zuerst unter „Begegnungen“.")

// The frontend's Reports list deliberately omits legacy and foreign entries.
// Check the actual ledger under runtime.mu without exposing the occupant,
// its state or its result. Integrated rounds always need an unused ID.
func (c *Controller) reportSlotAvailableLocked(matchID, account string, integrated bool) bool {
	if c.runtime.ledger == nil {
		return false
	}
	entry, exists := c.runtime.ledger.Entry(matchID)
	if !exists {
		return true
	}
	// Standalone observation retains the existing diagnostics for a replay
	// by the same account or a portal mismatch. It must never claim an
	// unassigned report or one belonging to a different account.
	return !integrated && (entry.Portal != c.portalAddress || entry.Account != "" && entry.ForAccount(account))
}

// StartObservation starts the sole observation for an own, server-authorized
// BnG match. A waiting-exit observation counts as active as well.
func (c *Controller) StartObservation(matchID string) Snapshot {
	return c.startObservationAt(matchID, "", nil, nil)
}

func (c *Controller) startObservationAt(matchID, staged string, ready chan error, launched <-chan watch.Launch) Snapshot {
	if !c.beginAction("Rundenbeobachtung wird vorbereitet …") {
		return c.cancelled()
	}
	if !matchIDPattern.MatchString(matchID) {
		return c.finish("Beobachtung nicht gestartet.", "Die Begegnungskennung ist ungültig.")
	}
	if !c.runtime.enabled {
		return c.finish("Beobachtung nicht gestartet.", "Der gemeinsame Zustandsordner ist nicht konfiguriert.")
	}
	c.runtime.transition.Lock()
	defer c.runtime.transition.Unlock()
	if c.runtime.lobbyOpen != (staged != "") {
		return c.finish("Beobachtung nicht gestartet.", "Im Netzwerkmenü wird die Beobachtung beim Start der gewerteten Runde aktiviert.")
	}
	c.runtime.mu.Lock()
	if c.runtime.observation != nil {
		c.runtime.mu.Unlock()
		return c.finish("Keine zweite Beobachtung.", "Die aktuelle Beobachtung einschließlich Spielende muss zuerst geschlossen sein.")
	}
	c.runtime.mu.Unlock()
	stored, _, ok := c.session()
	if !ok {
		return c.finish("Anmeldung erforderlich.", "Bitte melde dich zuerst mit deinem Zugangscode an.")
	}
	match, ok := c.ownMatch(matchID)
	if !ok || !hasAction(match.Actions, "observe") || match.Mode != "bng" ||
		(match.State != portal.StatePaired && match.State != portal.StateReported) ||
		(match.Role != portal.RoleGuest && match.Role != portal.RoleHost) ||
		(match.Role == portal.RoleHost && match.AppPaired) {
		return c.finish("Beobachtung nicht gestartet.", "Das Portal erlaubt die Beobachtung dieser eigenen Begegnung gerade nicht.")
	}
	c.mu.RLock()
	folder := c.config.GameFolder
	c.mu.RUnlock()
	if staged != "" {
		folder = staged
	}
	if folder == "" {
		var err error
		folder, err = c.detectGameFolder(c.ctx)
		if err != nil {
			return c.finish("Beobachtung nicht gestartet.", err.Error())
		}
		c.mu.RLock()
		config := runtimecfg.Config{WrapperPath: c.config.WrapperPath, GameFolder: folder}
		c.mu.RUnlock()
		if err := runtimecfg.Save(c.runtime.configPath, config); err != nil {
			return c.finish("Beobachtung nicht gestartet.", err.Error())
		}
		c.mu.Lock()
		c.config.GameFolder = folder
		c.revision++
		c.mu.Unlock()
	}
	if err := runtimecfg.ValidateFolderPath(folder); err != nil {
		return c.finish("Beobachtung nicht gestartet.", err.Error())
	}
	if err := watch.ValidateFolder(folder); err != nil {
		return c.finish("Beobachtung nicht gestartet.", "Der konfigurierte Spielordner enthält kein lesbares DATA/GAME.DAT.")
	}
	ctx, cancel := context.WithCancel(c.ctx)
	c.runtime.mu.Lock()
	if c.runtime.observation != nil {
		c.runtime.mu.Unlock()
		cancel()
		return c.finish("Keine zweite Beobachtung.", "Die aktuelle Beobachtung ist bereits aktiv.")
	}
	if !c.reportSlotAvailableLocked(matchID, stored.Player, staged != "") {
		c.runtime.mu.Unlock()
		cancel()
		return c.finish("Beobachtung nicht gestartet.", errReportSlot.Error())
	}
	c.runtime.generation++
	observation := &activeObservation{generation: c.runtime.generation, match: match, account: stored.Player, ctx: ctx, cancel: cancel, armResult: ready, integrated: staged != "", launched: launched}
	if match.Role == portal.RoleHost && c.runtime.presence != nil &&
		c.runtime.presence.matchID == matchID && strings.EqualFold(c.runtime.presence.account, stored.Player) &&
		c.runtime.presence.state == portal.PresenceWaiting {
		observation.presenceGen = c.runtime.presence.generation
	}
	c.runtime.observation = observation
	c.runtime.observationWG.Add(1)
	c.mu.Lock()
	c.revision++
	view := &ObservationView{Active: true, MatchID: match.ID, Game: match.Game, State: ObservationArmed,
		StateText: "Beobachtung wird vorbereitet", CanCancel: !observation.integrated, Timeline: make([]ObservationEventView, 0)}
	if entry, exists := c.reports[matchID]; exists && entry.Portal == c.portalAddress && entry.ForAccount(stored.Player) {
		report := reportView(entry)
		view.Report = &report
	}
	c.observation = view
	c.observationOwner = stored.Player
	c.mu.Unlock()
	c.runtime.mu.Unlock()
	go c.runObservation(observation, folder)
	return c.finish("Beobachtung gestartet. Warte auf die ausgewählte Runde.", "")
}

func (c *Controller) ownMatch(matchID string) (MatchView, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, match := range c.matches {
		if match.ID == matchID {
			return cloneMatches([]MatchView{match})[0], true
		}
	}
	return MatchView{}, false
}

func hasAction(actions []string, wanted string) bool {
	for _, action := range actions {
		if action == wanted {
			return true
		}
	}
	return false
}

func observationText(kind string) string {
	switch kind {
	case watch.EventArmed:
		return "Ausgangszustand erfasst; warte auf Worms 2."
	case watch.EventRunning:
		return "Ein Worms-2-Prozess wird beobachtet."
	case watch.EventGame:
		return "GAME.DAT dieser Runde wurde erfasst."
	case watch.EventCompleted:
		return "stats.dat wurde stabil im laufenden Spiel erfasst."
	case watch.EventEnded:
		return "Worms 2 wurde beendet; prüfe das Ergebnis."
	case watch.EventSettled:
		return "stats.dat wurde nach dem Spielende gelesen."
	case watch.EventFailed:
		return "Die Beobachtung hat ein Problem festgestellt."
	default:
		return "Beobachtungsstatus aktualisiert."
	}
}

func (c *Controller) watchEvent(observation *activeObservation, event watch.Event) {
	kind := event.Kind
	if kind == watch.EventCompleted {
		kind = ObservationCaptured
	}
	c.runtime.mu.Lock()
	current := c.runtime.observation == observation
	if current && event.Kind == watch.EventArmed && observation.armResult != nil {
		observation.armResult <- nil
		observation.armResult = nil
	}
	if current && event.Kind == watch.EventGame && !observation.cancelRequested {
		observation.gameSeen = true
		if observation.account != "" {
			c.runtime.gameSeen[observation.match.ID] = observation.account
		}
	}
	c.runtime.mu.Unlock()
	if !current {
		return
	}
	c.mu.Lock()
	if c.observation == nil || c.observation.MatchID != observation.match.ID {
		c.mu.Unlock()
		return
	}
	c.revision++
	state := kind
	if kind == watch.EventEnded || kind == watch.EventSettled {
		state = ObservationRunning
	}
	c.observation.State = state
	c.observation.StateText = observationText(event.Kind)
	c.observation.Timeline = append(c.observation.Timeline, ObservationEventView{
		State: state, Text: observationText(event.Kind), At: c.runtime.now().Format(time.RFC3339Nano),
	})
	if event.Kind == watch.EventFailed {
		c.observation.Error = "Die Prozess- oder Dateibeobachtung meldet ein Problem. Bei keinem verwertbaren Ergebnis bleibt der Browserweg verfügbar."
	}
	c.mu.Unlock()
	c.publish()
	if event.Kind == watch.EventGame {
		c.runtime.mu.Lock()
		// Invalidation can unlink the observation while the event is published.
		// Keep only the generation captured under the lock for the async call.
		generation := observation.presenceGen
		ready := false
		if generation != 0 && c.runtime.presence != nil && c.runtime.presence.generation == generation &&
			c.runtime.presence.state == portal.PresenceWaiting {
			c.runtime.presence.cancel()
			ready = c.runtime.presence.ready
		}
		c.runtime.mu.Unlock()
		if ready {
			go c.playPresence(generation)
		}
	}
}

func (c *Controller) runObservation(observation *activeObservation, folder string) {
	defer c.runtime.observationWG.Done()
	options := c.runtime.watchOptions
	options.Launched = observation.launched
	options.Report = func(event watch.Event) { c.watchEvent(observation, event) }
	round, err := c.runtime.runWatch(observation.ctx, folder, c.runtime.processes, options)
	c.runtime.mu.Lock()
	if observation.armResult != nil {
		observation.armResult <- errors.New("Die Beobachtung konnte den Ausgangszustand nicht erfassen.")
		observation.armResult = nil
		observation.presenceGen = 0
	}
	current := c.runtime.observation == observation
	c.runtime.mu.Unlock()
	if !current {
		return
	}
	if err == nil {
		c.captureDecision(observation, round)
	} else if observation.ctx.Err() == nil {
		c.failObservation(observation, "Die Beobachtung konnte nicht abgeschlossen werden. Keine neue Meldung wurde erzeugt; verwende den Browserweg.")
	}
	if round.Running {
		c.runtime.mu.Lock()
		stillCurrent := c.runtime.observation == observation
		c.runtime.mu.Unlock()
		if !stillCurrent {
			return
		}
		c.mu.Lock()
		c.revision++
		if c.observation != nil && c.observation.MatchID == observation.match.ID {
			c.observation.State = ObservationWaitingExit
			c.observation.StateText = "Ergebnis entschieden; warte auf das Ende des alten Spielprozesses"
			c.observation.CanCancel = false
			c.observation.Timeline = append(c.observation.Timeline, ObservationEventView{
				State: ObservationWaitingExit, Text: "Keine neue Beobachtung, bevor der ursprüngliche Prozess beendet ist.",
				At: c.runtime.now().Format(time.RFC3339Nano),
			})
		}
		c.mu.Unlock()
		c.publish()
		// Observation cancellation must not unlock a live process. Only client
		// shutdown stops this wait; ordinary cancel/logout never kills the game.
		err = c.runtime.waitForExit(c.ctx, round.Process, c.runtime.processes, c.runtime.watchOptions)
		if err != nil {
			c.runtime.mu.Lock()
			if c.runtime.observation == observation {
				observation.exitUncertain = true
			}
			c.runtime.mu.Unlock()
			c.failObservation(observation, "Das Ende des alten Spielprozesses ist nicht sicher feststellbar. Neue Beobachtungen bleiben gesperrt; verwende den Browserweg.")
			return
		}
		c.closeObservation(observation, true)
		return
	}
	c.closeObservation(observation, true)
}

func (c *Controller) captureDecision(observation *activeObservation, round watch.Round) {
	role := w2file.RoleGuest
	if observation.match.Role == portal.RoleHost {
		role = w2file.RoleHost
	}
	decision := w2file.Decide(round.Capture, w2file.Players{Role: role, Host: observation.match.Host, Guest: observation.match.Opponent})
	if decision.Report == nil {
		c.failObservation(observation, w2file.ReasonText(decision.Reason))
		return
	}
	// Serialize cancellation with Hold. If cancellation wins, no entry and no
	// send exist. If Hold wins, the pending entry is durable and survives cancel.
	c.runtime.mu.Lock()
	defer c.runtime.mu.Unlock()
	if c.runtime.observation != observation || observation.ctx.Err() != nil {
		return
	}
	entry, err := c.runtime.ledger.HoldFor(observation.account, observation.match.ID, observation.match.Game, c.portalAddress, *decision.Report, c.runtime.now())
	if err != nil {
		switch {
		case errors.Is(err, report.ErrDifferentReport):
			c.setObservationErrorLocked(observation, "Für diese Begegnung ist bereits eine abweichende Meldung gespeichert. Sie wird nicht verändert; verwende den Browserweg.")
			if existing, ok := c.runtime.ledger.Entry(observation.match.ID); ok {
				view := reportView(existing)
				c.mu.Lock()
				if c.observation != nil && c.observation.MatchID == observation.match.ID {
					c.observation.Report = cloneReport(&view)
				}
				c.mu.Unlock()
			}
		case errors.Is(err, report.ErrOtherPortal):
			c.setObservationErrorLocked(observation, "Die gespeicherte Meldung gehört zu einem anderen Portal. Sie wird nicht verändert und nicht gesendet; verwende den Browserweg.")
		case errors.Is(err, report.ErrOtherAccount):
			c.setObservationErrorLocked(observation, report.ErrOtherAccount.Error())
		default:
			c.setObservationErrorLocked(observation, "Das Ergebnis konnte nicht dauerhaft im Meldungsledger gespeichert werden. Es wurde nichts gesendet; verwende den Browserweg.")
		}
		return
	}
	observation.held = true
	c.mu.Lock()
	c.revision++
	if c.observation != nil && c.observation.MatchID == observation.match.ID {
		c.observation.State = ObservationCaptured
		c.observation.StateText = "Ergebnis geprüft und vor dem Senden dauerhaft gespeichert"
		c.observation.CanCancel = false
		c.observation.Result = reportText(&decision.Report.Winner, &decision.Report.Seconds)
		c.observation.Error = ""
		view := reportView(entry)
		c.observation.Report = &view
		c.reports[entry.MatchID] = entry
		c.observation.Timeline = append(c.observation.Timeline, ObservationEventView{
			State: ObservationCaptured, Text: "Validiertes Ergebnis ist im lokalen Meldungsledger gespeichert.",
			At: c.runtime.now().Format(time.RFC3339Nano),
		})
	}
	c.mu.Unlock()
	go c.publish()
	c.queueReport(entry.MatchID)
}

func (c *Controller) failObservation(observation *activeObservation, message string) {
	c.runtime.mu.Lock()
	defer c.runtime.mu.Unlock()
	c.setObservationErrorLocked(observation, message)
}

func (c *Controller) setObservationErrorLocked(observation *activeObservation, message string) {
	if c.runtime.observation != observation {
		return
	}
	c.mu.Lock()
	c.revision++
	if c.observation != nil && c.observation.MatchID == observation.match.ID {
		c.observation.State = ObservationFailed
		c.observation.StateText = "Keine neue automatische Meldung"
		c.observation.Error = message
		c.observation.CanCancel = !observation.integrated && !observation.held && !observation.exitUncertain
		c.observation.Timeline = append(c.observation.Timeline, ObservationEventView{
			State: ObservationFailed, Text: message, At: c.runtime.now().Format(time.RFC3339Nano),
		})
	}
	c.mu.Unlock()
	go c.publish()
}

func (c *Controller) closeObservation(observation *activeObservation, closePresence bool) {
	c.runtime.mu.Lock()
	if c.runtime.observation != observation {
		c.runtime.mu.Unlock()
		return
	}
	c.runtime.observation = nil
	observation.cancel()
	presenceGen := observation.presenceGen
	c.mu.Lock()
	c.revision++
	if c.observation != nil && c.observation.MatchID == observation.match.ID {
		c.observation.Active = false
		c.observation.State = ObservationClosed
		c.observation.StateText = "Beobachtung geschlossen"
		c.observation.CanCancel = false
		c.observation.Timeline = append(c.observation.Timeline, ObservationEventView{
			State: ObservationClosed, Text: "Beobachtung geschlossen; eine neue Begegnung kann ausgewählt werden.",
			At: c.runtime.now().Format(time.RFC3339Nano),
		})
	}
	c.clearFinishedObservationLocked()
	c.mu.Unlock()
	c.runtime.mu.Unlock()
	c.publish()
	if closePresence && presenceGen != 0 {
		c.closePresence(presenceGen)
	}
}

// CancelObservation cancels only before Hold. A held report remains durable;
// a live process remains locked until WaitForExit proves its identity gone.
func (c *Controller) CancelObservation() Snapshot {
	if !c.beginAction("Beobachtung wird abgebrochen …") {
		return c.cancelled()
	}
	c.runtime.mu.Lock()
	observation := c.runtime.observation
	if observation == nil {
		c.runtime.mu.Unlock()
		return c.finish("Keine aktive Beobachtung.", "")
	}
	if observation.integrated {
		c.runtime.mu.Unlock()
		return c.finish("Automatische Beobachtung.", "Die Beobachtung gehört zur laufenden Netzwerkpartie.")
	}
	if observation.exitUncertain {
		c.runtime.mu.Unlock()
		return c.finish("Beobachtung bleibt gesperrt.", "Das Ende des alten Spielprozesses ist unklar; ein Abbruch darf diese Sicherheitssperre nicht aufheben.")
	}
	if observation.held {
		c.runtime.mu.Unlock()
		return c.finish("Beobachtung läuft bis zum Spielende weiter.", "Die gespeicherte Meldung bleibt erhalten; das alte Spiel muss vor einer neuen Beobachtung enden.")
	}
	if observation.cancelRequested {
		c.runtime.mu.Unlock()
		return c.finish("Abbruch ist bereits angefordert; die sichere Sperre bleibt bis zum Abschluss aktiv.", "")
	}
	observation.cancelRequested = true
	// Cancellation owns the final presence update. Otherwise the watcher
	// can also close this generation and race a successful "closed" reply.
	presenceGen := observation.presenceGen
	observation.presenceGen = 0
	observation.cancel()
	c.mu.Lock()
	c.revision++
	if c.observation != nil && c.observation.MatchID == observation.match.ID {
		c.observation.Active = true
		c.observation.State = ObservationRunning
		c.observation.StateText = "Abbruch angefordert; warte auf den sicheren Abschluss"
		c.observation.CanCancel = false
	}
	c.mu.Unlock()
	c.runtime.mu.Unlock()
	if presenceGen != 0 {
		c.closePresence(presenceGen)
	}
	return c.finish("Abbruch angefordert. Vor dem Speichern wurde nichts gesendet; eine neue Beobachtung bleibt bis zum sicheren Abschluss gesperrt.", "")
}

func (c *Controller) gameSeenLocked(matchID, account string) bool {
	seenBy := c.runtime.gameSeen[matchID]
	return account != "" && seenBy != "" && strings.EqualFold(seenBy, account)
}

func (c *Controller) pruneGameSeen(account string) {
	c.runtime.mu.Lock()
	for matchID, seenBy := range c.runtime.gameSeen {
		if !strings.EqualFold(seenBy, account) {
			delete(c.runtime.gameSeen, matchID)
		}
	}
	c.runtime.mu.Unlock()
}

func (c *Controller) clearGameSeen() {
	c.runtime.mu.Lock()
	c.runtime.gameSeen = make(map[string]string)
	c.runtime.mu.Unlock()
}

// linkPresenceToObservationLocked also covers StartObservation followed by
// ConfirmHostWaiting. The caller holds runtime.mu.
func (c *Controller) linkPresenceToObservationLocked(matchID string, generation uint64) {
	observation := c.runtime.observation
	if observation != nil && observation.match.ID == matchID && observation.match.Role == portal.RoleHost && observation.presenceGen == 0 {
		observation.presenceGen = generation
	}
}

// ConfirmHostWaiting is the only source of waiting presence. It is explicit,
// host-only and never inferred from a running game process.
func (c *Controller) ConfirmHostWaiting(matchID string) Snapshot {
	return c.confirmWaiting(matchID, false)
}

func (c *Controller) confirmWaiting(matchID string, integrated bool) Snapshot {
	c.runtime.transition.Lock()
	open := c.runtime.lobbyOpen
	c.runtime.transition.Unlock()
	if open != integrated {
		return c.Snapshot()
	}
	if !c.beginAction("Host-Wartestatus wird bestätigt …") {
		return c.cancelled()
	}
	if !matchIDPattern.MatchString(matchID) {
		return c.finish("Hoststatus nicht gesendet.", "Die Begegnungskennung ist ungültig.")
	}
	stored, _, ok := c.session()
	if !ok {
		return c.finish("Anmeldung erforderlich.", "Bitte melde dich zuerst an.")
	}
	match, ok := c.ownMatch(matchID)
	if !ok || match.Role != portal.RoleHost || match.AppPaired || match.State != portal.StatePaired || !hasAction(match.Actions, "host-presence") {
		return c.finish("Hoststatus nicht gesendet.", "Nur dein eigener PC-Host ohne gekoppelte App kann den Wartestatus bestätigen.")
	}
	c.runtime.mu.Lock()
	if c.runtime.presence != nil && c.runtime.presence.matchID == matchID && strings.EqualFold(c.runtime.presence.account, stored.Player) &&
		c.runtime.presence.state == portal.PresenceWaiting && !c.runtime.presence.closing {
		generation := c.runtime.presence.generation
		c.linkPresenceToObservationLocked(matchID, generation)
		gameSeen := c.gameSeenLocked(matchID, stored.Player)
		if gameSeen {
			c.runtime.presence.cancel()
		}
		c.runtime.mu.Unlock()
		if gameSeen {
			if err := c.playPresence(generation); err != nil {
				return c.finish("Spielbeginn nicht bestätigt.", portalError(err))
			}
			return c.finish("Spielbeginn bestätigt; der Wartestatus ist beendet.", "")
		}
		return c.finish("Host-Wartestatus ist bereits aktiv.", "")
	}
	previous := c.runtime.presence
	c.runtime.mu.Unlock()
	if previous != nil {
		c.closePresence(previous.generation)
	}
	heartbeatCtx, heartbeatCancel := context.WithCancel(c.ctx)
	c.runtime.mu.Lock()
	c.runtime.generation++
	generation := c.runtime.generation
	gameSeen := c.gameSeenLocked(matchID, stored.Player)
	initialState := portal.PresenceWaiting
	if gameSeen {
		initialState = ""
	}
	c.runtime.presence = &hostPresence{generation: generation, matchID: matchID, account: stored.Player, state: initialState, cancel: heartbeatCancel, integrated: integrated}
	// Link before the initial RPC so EventGame can be recorded under this lock
	// while that RPC is still blocked.
	c.linkPresenceToObservationLocked(matchID, generation)
	c.runtime.mu.Unlock()
	if gameSeen {
		c.runtime.mu.Lock()
		if c.runtime.presence != nil && c.runtime.presence.generation == generation {
			c.runtime.presence.ready = true
		}
		c.runtime.mu.Unlock()
		if err := c.playPresence(generation); err != nil {
			return c.finish("Spielbeginn nicht bestätigt.", portalError(err))
		}
		return c.finish("Spielbeginn bestätigt; es wurde kein veralteter Wartestatus gesendet.", "")
	}
	callCtx, callCancel := context.WithTimeout(c.ctx, 15*time.Second)
	err := c.sendPresence(callCtx, generation, portal.PresenceWaiting, stored.Token)
	callCancel()
	c.runtime.mu.Lock()
	gameDuringWaiting := c.gameSeenLocked(matchID, stored.Player)
	if err == nil && c.runtime.presence != nil && c.runtime.presence.generation == generation && !c.runtime.presence.closing {
		c.runtime.presence.ready = true
		if !gameDuringWaiting {
			c.mu.Lock()
			c.revision++
			for index := range c.matches {
				if c.matches[index].ID == matchID {
					c.matches[index].HostState = portal.PresenceWaiting
					c.matches[index].HostStateText = hostStateText(portal.PresenceWaiting)
				}
			}
			c.mu.Unlock()
		}
	}
	c.runtime.mu.Unlock()
	if err != nil {
		c.handlePresenceFailure(generation, stored.Token, err)
		return c.finish("Hoststatus nicht gesendet.", portalError(err))
	}
	if gameDuringWaiting {
		if err := c.playPresence(generation); err != nil {
			return c.finish("Spielbeginn nicht bestätigt.", portalError(err))
		}
		return c.finish("Spielbeginn bestätigt; der Wartestatus ist beendet.", "")
	}
	c.runtime.presenceWG.Add(1)
	go c.hostHeartbeat(heartbeatCtx, generation)
	return c.finish("Host wartet jetzt im Spiel. Der Status wird alle 30 Sekunden erneuert, bis das Spiel beginnt oder endet.", "")
}

func (c *Controller) hostHeartbeat(ctx context.Context, generation uint64) {
	defer c.runtime.presenceWG.Done()
	wait := c.runtime.heartbeat
	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-c.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		c.runtime.mu.Lock()
		paused := c.runtime.presence != nil && c.runtime.presence.generation == generation && c.runtime.presence.guestPresent
		c.runtime.mu.Unlock()
		if paused {
			continue
		}
		stored, _, ok := c.session()
		if !ok {
			return
		}
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := c.sendPresence(callCtx, generation, portal.PresenceWaiting, stored.Token)
		cancel()
		wait = c.runtime.heartbeat
		var api *portal.APIError
		if errors.As(err, &api) {
			if api.Status == 429 && api.RetryAfter > wait {
				wait = api.RetryAfter
			}
			if api.Status == http.StatusUnauthorized {
				c.invalidatePresence(generation, err)
				c.expireRuntimeSession(stored.Token)
				return
			}
			if !api.Retryable {
				c.invalidatePresence(generation, err)
				return
			}
		}
	}
}

func (c *Controller) invalidatePresence(generation uint64, cause error) bool {
	c.runtime.mu.Lock()
	presence := c.runtime.presence
	if presence == nil || presence.generation != generation {
		c.runtime.mu.Unlock()
		return false
	}
	presence.closing = true
	presence.cancel()
	matchID := presence.matchID
	c.runtime.presence = nil
	if c.runtime.observation != nil && c.runtime.observation.presenceGen == generation {
		c.runtime.observation.presenceGen = 0
	}
	c.mu.Lock()
	c.revision++
	for index := range c.matches {
		if c.matches[index].ID == matchID {
			c.matches[index].HostState = ""
			c.matches[index].HostStateText = "Hoststatus unbekannt"
			c.matches[index].HostUntil = ""
		}
	}
	c.status = "Hoststatus beendet."
	c.failure = portalError(cause)
	c.mu.Unlock()
	c.runtime.mu.Unlock()
	c.publish()
	return true
}

func (c *Controller) handlePresenceFailure(generation uint64, token string, err error) {
	if c.invalidatePresence(generation, err) && unauthorized(err) {
		c.expireRuntimeSession(token)
	}
}

// Presence can fail inside an active command, so it must not wait for it.
func (c *Controller) expireRuntimeSession(token string) {
	go c.expireRuntimeSessionNow(token)
}

// Check the token under the command semaphore, before publishing anything
// or clearing the protected session. A late 401 has no effect on a new login.
func (c *Controller) expireRuntimeSessionNow(token string) {
	select {
	case <-c.ctx.Done():
		return
	case <-c.commands:
	}
	stored, _, ok := c.session()
	if !ok || stored.Token != token || c.ctx.Err() != nil {
		c.commands <- struct{}{}
		return
	}
	c.markBusy("Die abgelaufene Sitzung wird entfernt …")
	c.finishExpired("Die Sitzung ist abgelaufen oder ungültig. Bitte melde dich erneut an. Beobachtung und gespeicherte Meldungen bleiben erhalten.")
}

func (c *Controller) sendPresence(ctx context.Context, generation uint64, state, token string) error {
	// Heartbeat, playing and closed are serialized. The generation/state check
	// after acquiring this lock prevents an old waiting call from following a
	// newer playing/closed call or another match.
	c.runtime.presenceCall.Lock()
	defer c.runtime.presenceCall.Unlock()
	c.runtime.mu.Lock()
	presence := c.runtime.presence
	valid := presence != nil && presence.generation == generation
	if valid {
		switch state {
		case portal.PresenceWaiting:
			// A guest can join while the timer's heartbeat is queued behind Home.
			valid = presence.state == portal.PresenceWaiting && !presence.closing && !presence.guestPresent
		case portal.PresencePlaying:
			valid = (presence.state == portal.PresenceWaiting || presence.state == "") && !presence.closing
		case portal.PresenceClosed:
			valid = presence.state != portal.PresenceClosed
		}
	}
	matchID := ""
	if valid {
		matchID = presence.matchID
	}
	c.runtime.mu.Unlock()
	if !valid || token == "" {
		return context.Canceled
	}
	// A game event can cancel a heartbeat queued behind a Home request.
	if err := ctx.Err(); err != nil {
		return err
	}
	receipt, err := c.portal.Presence(ctx, token, matchID, state)
	if err != nil {
		return err
	}
	c.runtime.mu.Lock()
	if c.runtime.presence != nil && c.runtime.presence.generation == generation {
		c.runtime.presence.lease = receipt.Lease
		if state == portal.PresenceClosed {
			c.runtime.presence.state = state
		} else if !c.runtime.presence.closing && c.runtime.presence.state != portal.PresenceClosed {
			c.runtime.presence.state = state
		}
	}
	c.runtime.mu.Unlock()
	return nil
}

func (c *Controller) playPresence(generation uint64) error {
	// A missing session is not an RPC attempt and must not consume the one-shot
	// transition. This is what permits EventGame -> re-login -> confirm.
	stored, _, ok := c.session()
	if !ok {
		return context.Canceled
	}
	c.runtime.mu.Lock()
	presence := c.runtime.presence
	observation := c.runtime.observation
	if presence == nil || presence.generation != generation || presence.closing || presence.playAttempted ||
		!strings.EqualFold(presence.account, stored.Player) || !c.gameSeenLocked(presence.matchID, stored.Player) {
		c.runtime.mu.Unlock()
		return context.Canceled
	}
	if observation != nil && (observation.presenceGen != generation || observation.match.ID != presence.matchID ||
		!strings.EqualFold(observation.account, stored.Player) || observation.cancelRequested) {
		c.runtime.mu.Unlock()
		return context.Canceled
	}
	presence.playAttempted = true
	matchID := presence.matchID
	account := presence.account
	c.runtime.mu.Unlock()
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	if err := c.sendPresence(ctx, generation, portal.PresencePlaying, stored.Token); err != nil {
		c.handlePresenceFailure(generation, stored.Token, err)
		return err
	}
	current, _, signedIn := c.session()
	c.runtime.mu.Lock()
	presence = c.runtime.presence
	valid := signedIn && strings.EqualFold(current.Player, account) && presence != nil &&
		presence.generation == generation && presence.matchID == matchID && strings.EqualFold(presence.account, account) &&
		presence.state == portal.PresencePlaying && !presence.closing && c.gameSeenLocked(matchID, account)
	if observation != nil {
		valid = valid && c.runtime.observation == observation && observation.presenceGen == generation &&
			observation.match.ID == matchID && !observation.cancelRequested
	} else {
		valid = valid && c.runtime.observation == nil
	}
	if valid {
		presence.cancel() // stop waiting heartbeats immediately after playing
		c.mu.Lock()
		c.revision++
		for index := range c.matches {
			if c.matches[index].ID == matchID {
				c.matches[index].HostState = portal.PresencePlaying
				c.matches[index].HostStateText = hostStateText(portal.PresencePlaying)
				c.matches[index].HostUntil = ""
			}
		}
		c.mu.Unlock()
	}
	c.runtime.mu.Unlock()
	if valid {
		c.publish()
		return nil
	}
	return context.Canceled
}

func (c *Controller) closePresence(generation uint64) {
	stored, _, _ := c.session()
	c.runtime.mu.Lock()
	presence := c.runtime.presence
	if presence == nil || presence.generation != generation {
		c.runtime.mu.Unlock()
		return
	}
	if !strings.EqualFold(stored.Player, presence.account) {
		stored.Token = ""
	}
	presence.closing = true
	presence.cancel()
	matchID := presence.matchID
	c.runtime.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	err := c.sendPresence(ctx, generation, portal.PresenceClosed, stored.Token)
	cancel()
	c.runtime.mu.Lock()
	if c.runtime.presence != nil && c.runtime.presence.generation == generation {
		c.runtime.presence.cancel()
		c.mu.Lock()
		c.revision++
		for index := range c.matches {
			if c.matches[index].ID == matchID {
				c.matches[index].HostUntil = ""
				if err == nil {
					c.matches[index].HostState = portal.PresenceClosed
					c.matches[index].HostStateText = hostStateText(portal.PresenceClosed)
				} else {
					c.matches[index].HostState = ""
					c.matches[index].HostStateText = "Hoststatus unbekannt"
				}
			}
		}
		c.mu.Unlock()
		c.runtime.presence.state = portal.PresenceClosed
		c.runtime.presence = nil
	}
	c.runtime.mu.Unlock()
	c.publish()
}

func (c *Controller) closeRuntime() {
	c.runtime.mu.Lock()
	if c.runtime.observation != nil {
		c.runtime.observation.cancelRequested = true
		c.runtime.observation.presenceGen = 0
		c.runtime.observation.cancel()
	}
	presenceGen := uint64(0)
	if c.runtime.presence != nil {
		presenceGen = c.runtime.presence.generation
		c.runtime.presence.cancel()
	}
	c.runtime.mu.Unlock()
	if presenceGen != 0 {
		c.closePresence(presenceGen)
	}
}

func (c *Controller) waitRuntime() {
	if !c.runtime.enabled {
		return
	}
	c.runtime.observationWG.Wait()
	c.runtime.presenceWG.Wait()
	c.runtime.workerWG.Wait()
	if c.runtime.processLock != nil {
		_ = c.runtime.processLock.Close()
	}
}
