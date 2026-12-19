package netmenu

import (
	"context"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/clientapp"
	"bngpilot/pc-helper/internal/dptransport"
	"bngpilot/pc-helper/internal/lobby"
	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/pregame"
	"bngpilot/pc-helper/internal/roundpc"
	"bngpilot/pc-helper/internal/w2file"
	"bngpilot/pc-helper/internal/watch"
)

var errPair = errors.New("Die Begegnung passt nicht zu Konto, Rolle, Server oder Raum. Aktualisiere deine Begegnungen.")

// A 16-byte nickname plus this marker fits a 19-byte lobby game title.
// Only use it after resolving the actual relay owner. The DirectPlay
// application ID independently prevents joins of a different setup type.
const multiPrefix = "2T "

func multiOffer(o lobby.GameOffer) bool {
	return o.RelayName != "" && o.Name == multiPrefix+o.RelayName
}

// A server may list only the host alias even if it received a 2T title.
// Require explicit guest selection for these unmarked games. validateOffer
// also checks the resolved owner, protection and room before connecting.
func supportsAliasSelection(server string) bool {
	return server == lobby.Networks333 || server == lobby.FragNet
}

func offerTitle(nick, server string, multi bool) string {
	// Keep the marker for Frag-Net peers that receive the original title.
	// Both sides must explicitly select the mode for an unmarked offer.
	if multi && server != lobby.Networks333 {
		return multiPrefix + nick
	}
	return nick
}

func paired(s clientapp.Snapshot, v lobby.Snapshot, id string, hosting bool, now time.Time) (clientapp.MatchView, error) {
	for i, p := range s.Matches {
		if p.ID != id || id == "" {
			continue
		}
		if slices.ContainsFunc(s.Matches[i+1:], func(other clientapp.MatchView) bool { return other.ID == id }) {
			return clientapp.MatchView{}, errPair
		}
		expires, err := time.Parse(time.RFC3339Nano, p.Expires)
		self, role := p.Opponent, portal.RoleGuest
		if hosting {
			self, role = p.Host, portal.RoleHost
		}
		observe := slices.Contains(p.Actions, "observe")
		eligible := p.Mode == "bng" && observe ||
			p.Mode == "roper" && !observe && (hosting || slices.Contains(p.Actions, "cancel"))
		if err != nil || !expires.After(now) || p.State != portal.StatePaired || p.HostState == portal.PresenceClosed ||
			!s.Auth.SignedIn || !strings.EqualFold(s.Auth.Player, self) ||
			!strings.EqualFold(v.Nickname, self) || p.Server != v.Server || p.Room != v.RoomName || p.Role != role || p.Host == "" || p.Opponent == "" ||
			strings.EqualFold(p.Host, p.Opponent) || !eligible ||
			(hosting && (p.AppPaired || !slices.Contains(p.Actions, "host-presence"))) || p.PCWinner != nil || p.Winner != nil {
			return clientapp.MatchView{}, errPair
		}
		for _, r := range s.Reports {
			if r.MatchID == id {
				return clientapp.MatchView{}, errors.New("Zu dieser Begegnung gibt es schon eine Ergebnismeldung.")
			}
		}
		return p, nil
	}
	return clientapp.MatchView{}, errPair
}

// Only a new join needs a waiting Android host. Older portals omit both
// fields. An existing guest can see "playing" during the final launch check.
func initialPair(s clientapp.Snapshot, v lobby.Snapshot, id string, hosting bool, now time.Time) (clientapp.MatchView, error) {
	p, err := paired(s, v, id, hosting, now)
	if err != nil {
		return p, err
	}
	if p.AppPaired && p.Mode != "bng" {
		return clientapp.MatchView{}, errPair
	}
	if p.AppPaired && (p.HostState != "" || p.HostUntil != "") {
		until, err := time.Parse(time.RFC3339Nano, p.HostUntil)
		if p.HostState != portal.PresenceWaiting || err != nil || !until.After(now) {
			return clientapp.MatchView{}, errPair
		}
	}
	return p, nil
}

func (m *Menu) checkPairing(a *attempt, v lobby.Snapshot) error {
	if !sameRoom(a.offer, v) {
		return lobby.ErrStale
	}
	if a.groupPlay() && a.peer != nil {
		return a.checkSeats(v, a.session.Snapshot())
	}
	if a.duel != nil {
		return a.checkDuel(v, a.session.Snapshot())
	}
	if a.match.ID == "" {
		return nil
	}
	return a.checkRanked(m.o.Controller.Snapshot(), v, a.session.Snapshot(), time.Now())
}
func validateOffer(q Command, o lobby.GameOffer, v lobby.Snapshot, p clientapp.MatchView) error {
	if !q.validTrioHint(o.Server) {
		return lobby.ErrStale
	}
	if q.Trio || trioOffer(o) {
		if !q.validTrio() || p.ID != "" {
			return errPair
		}
		if !supportsAliasSelection(o.Server) || (!trioOffer(o) && o.Name != o.RelayName) {
			return lobby.ErrStale
		}
	}
	markedGroup := groupOfferSize(o)
	if q.GroupSize != 0 || markedGroup != 0 {
		if !q.validGroup() || p.ID != "" {
			return errPair
		}
		if !supportsAliasSelection(o.Server) || (markedGroup != 0 && markedGroup != q.GroupSize) ||
			(markedGroup == 0 && o.Name != o.RelayName) {
			return lobby.ErrStale
		}
	}
	if (multiOffer(o) || q.MultiTeam) && (p.ID != "" || q.MatchID != "") {
		return errPair
	}
	if q.MultiTeam && (!supportsAliasSelection(o.Server) || o.Name != o.RelayName) {
		return lobby.ErrStale
	}
	if !sameRoom(o, v) || o.GameID != q.GameID || o.Name != q.Title || o.Protected != q.Protected || o.Protected != (q.Password != "") ||
		o.RelayName == "" || strings.EqualFold(o.RelayName, v.Nickname) {
		return lobby.ErrStale
	}
	if p.ID != "" && (!strings.EqualFold(o.RelayName, p.Host) || (!strings.EqualFold(o.Name, p.Host) && !strings.EqualFold(o.Name, p.Game))) {
		return errPair
	}
	return nil
}
func (m *Menu) prepare(life context.Context, q Command, v lobby.Snapshot) error {
	controller := m.o.Controller
	ctx, cancel := context.WithTimeout(life, 90*time.Second)
	defer cancel()
	if (q.Action == "host-duel") != (q.duel != nil) {
		return lobby.ErrStale
	}
	if q.duel != nil {
		refresh, stop := context.WithTimeout(ctx, 25*time.Second)
		err := q.duel.refresh(refresh, m.lobby)
		stop()
		if err != nil {
			return err
		}
	}
	if err := controller.CheckNetworkStart(ctx); err != nil {
		return err
	}
	a := &attempt{trio: q.Trio, groupSize: q.GroupSize, nickname: v.Nickname, hosting: q.Action == "host" || q.Action == "host-duel", room: v.RoomName, nation: v.Nation, rematchGroup: q.rematchGroup, duel: q.duel}
	m.current = a
	if q.MatchID != "" {
		s := controller.Refresh()
		if s.Error != "" {
			return errors.New(s.Error)
		}
		p, err := initialPair(s, v, q.MatchID, a.hosting, time.Now())
		if err != nil {
			return err
		}
		a.match = p
		title := q.Title
		if a.hosting {
			title = v.Nickname
		}
		if err := rankedOffer(s.Matches, p, title); err != nil {
			return err
		}
		if err := a.bindPlayers(v, a.hosting); err != nil {
			return err
		}
		if err := controller.NetworkPaired(p.ID); err != nil {
			return err
		}
		if !a.hosting {
			if err := a.selectRankedGuest(q, v); err != nil {
				return err
			}
		}
	}
	folder, err := controller.NetworkGameFolder(ctx)
	if err != nil {
		return err
	}
	if err := dptransport.CheckInstallation(folder); err != nil {
		return err
	}
	server := v.Server
	if m.o.loopback {
		server = "LOOPBACK"
	}
	// Check the portal guest's relay owner before copying the game files.
	if !a.hosting && a.match.ID != "" {
		if err := a.resolveGuest(ctx, m.lobby, q, v); err != nil {
			return err
		}
	}
	profile, err := roundpc.Prepare(ctx, folder, filepath.Join(m.o.StateDir, "rounds"), server, v.Nickname)
	if err != nil {
		return err
	}
	a.profile = profile
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.o.Apply != nil {
		if err = m.o.Apply(m.o.StateDir, folder, profile.Dir()); err != nil {
			return err
		}
		// Applying the user's settings is synchronous and cannot observe
		// cancellation itself. Do not resolve a game or start a peer after it.
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if now := m.lobby.Snapshot(); !now.Connected || v.Connection != now.Connection || v.RoomID != now.RoomID {
		return lobby.ErrStale
	}
	cfg := dptransport.Config{Trio: q.Trio, GroupSize: q.GroupSize, Hosting: a.hosting, GameFolder: profile.Dir(), Server: server, Nickname: v.Nickname, Password: q.Password, MultiTeam: q.MultiTeam}
	cfg.TeamEdit = !cfg.Trio && cfg.GroupSize == 0 && a.match.ID == ""
	opponent := a.match.Opponent
	if !a.hosting {
		if a.match.ID == "" {
			if err := a.resolveGuest(ctx, m.lobby, q, v); err != nil {
				return err
			}
		}
		o := a.offer
		if a.groupSize != 0 {
			id := groupRoomPlayer(v, o.RelayName)
			if id == 0 || groupRoomPlayer(m.lobby.Snapshot(), o.RelayName) != id {
				return errors.New("Der Gastgeber im Raum hat sich geändert. Wähle das Angebot erneut.")
			}
			a.seatIDs[0] = id
		}
		if a.match.ID != "" {
			if err := a.rankedRoom(m.lobby.Snapshot()); err != nil {
				return err
			}
		}
		cfg.Trio = q.resolvedTrio(o)
		cfg.TeamEdit = !cfg.Trio && cfg.GroupSize == 0 && a.match.ID == ""
		a.trio = cfg.Trio
		cfg.MultiTeam = q.MultiTeam || multiOffer(o)
		cfg.RelayHost = o.RelayName
		opponent = o.RelayName
	}
	if a.groupPlay() {
		m.series = nil
	}
	m.state.Status = "DirectPlay wird verbunden …"
	m.emit()
	if err := ctx.Err(); err != nil {
		return err
	}
	peer, err := dptransport.Start(life, cfg)
	if err != nil {
		return err
	}
	a.peer = peer
	a.maps = mapPreview{ctx: life, generate: profile.Generate}
	if peer.Trio != cfg.Trio || peer.GroupSize != cfg.GroupSize {
		return lobby.ErrStale
	}
	setupConfig := pregame.Config{GameFolder: profile.Dir(), Hosting: a.hosting, Nickname: v.Nickname, Nation: v.Nation, Opponent: opponent, GuestManagement: a.match.ID == "" && !a.groupPlay() && (!cfg.MultiTeam || peer.TeamEdit), ConfirmSetup: a.match.ID == "" && peer.TeamEdit,
		ID: peer.ID, Send: peer.Send, Ranked: a.match.Mode == "bng", ManualRoper: a.match.Mode == "roper", TeamEdit: peer.TeamEdit, MultiTeam: cfg.MultiTeam, Settings: q.Settings, Generate: a.maps.round}
	if a.duel != nil {
		a.bindDuel(&setupConfig, func() error {
			ctx, cancel := context.WithTimeout(life, 15*time.Second)
			defer cancel()
			return m.refreshSeats(ctx, a)
		})
	}
	if a.match.ID != "" {
		setupConfig.Send = a.rankedSender(func() error {
			ctx, cancel := context.WithTimeout(life, 15*time.Second)
			defer cancel()
			// Map generation can take minutes. Recheck the actual portal
			// record and room just before final readiness or launch.
			if s := controller.Refresh(); s.Error != "" {
				return errors.New(s.Error)
			}
			return m.refreshSeats(ctx, a)
		}, peer.Send)
	}
	if a.groupPlay() {
		setupConfig.TrioPreflight = func() error {
			ctx, cancel := context.WithTimeout(life, 15*time.Second)
			defer cancel()
			if err := m.refreshSeats(ctx, a); err != nil {
				return err
			}
			return controller.CheckNetworkStart(ctx)
		}
	}
	err = a.begin(setupConfig)
	if err != nil {
		return err
	}
	if a.hosting {
		now := m.lobby.Snapshot()
		if !now.Connected || v.Connection != now.Connection || v.RoomID != now.RoomID {
			return lobby.ErrStale
		}
		if a.rematchGroup != nil && !a.rematchGroup.present(now) {
			return errGroupChanged
		}
		if a.duel != nil {
			// Profile staging and DirectPlay startup can outlast a login.
			if err := a.duel.refresh(ctx, m.lobby); err != nil {
				return err
			}
		}
		title := offerTitle(v.Nickname, v.Server, cfg.MultiTeam)
		if a.groupPlay() && v.Server != lobby.Networks333 {
			title = groupPrefix(a.seatCount()) + v.Nickname
		}
		a.offer, err = m.lobby.PublishGame(ctx, title, q.Password != "")
		if err != nil {
			return err
		}
		if a.duel != nil {
			if err := m.lobby.Refresh(ctx); err != nil {
				return err
			}
			if err := a.duelRoom(m.lobby.Snapshot()); err != nil {
				return err
			}
		}
		if a.match.ID != "" {
			if err = controller.NetworkWaiting(a.match.ID); err != nil {
				return err
			}
			a.waiting = true
		}
	} else {
		a.deadline = time.Now().Add(45 * time.Second)
	}
	if !sameRoom(a.offer, m.lobby.Snapshot()) || v.Connection != a.offer.Connection {
		return lobby.ErrStale
	}
	m.state.Status = ""
	m.state.MatchID = a.match.ID
	m.state.Offer = &a.offer
	return nil
}

// Map generation on a slow peer may outlast the initial handshake. Anchor
// both limits to the first check so repeated packets cannot prolong a start.
func (a *attempt) startDeadline(now time.Time, starting, prepared bool) {
	if !starting {
		a.startedCheck, a.deadline = time.Time{}, time.Time{}
		return
	}
	if a.startedCheck.IsZero() {
		a.startedCheck = now
		a.deadline = now.Add(time.Minute)
	}
	if prepared && now.Before(a.deadline) {
		a.deadline = a.startedCheck.Add(4 * time.Minute)
	}
}

func (m *Menu) advance() {
	a := m.current
	v := a.session.Snapshot()
	if a.match.ID == "" && !a.groupPlay() {
		a.observeSetupSeats(m.lobby.Snapshot(), v)
	}
	// A new guest may not have appeared on a previous room poll. Retrieve
	// a fresh membership list before enabling team selection on any PC.
	if a.match.ID != "" && v.Guest == "" {
		// A DirectPlay guest can rejoin the same lobby session. Keep the
		// original lobby IDs and check them again on the next hello.
		a.ranked.joined = false
	}
	if a.groupPlay() && v.TeamRevision != 0 && a.seatIDs[a.seatCount()-1] == 0 ||
		a.match.ID != "" && v.Host != "" && v.Guest != "" && !a.ranked.joined {
		ctx, cancel := context.WithTimeout(m.ctx, 15*time.Second)
		err := m.refreshSeats(ctx, a)
		cancel()
		if err != nil {
			m.failed(err)
			return
		}
	}
	if a.waiting {
		m.o.Controller.NetworkGuest(a.match.ID, v.Guest != "")
	}
	bound := a.hosting || v.Trio && v.Seat > 0 || !v.Trio && v.Guest != ""
	if v.Starting || bound {
		a.startDeadline(time.Now(), v.Starting, a.session.WaitingForLaunch())
	}
	if v.Starting {
		m.state.Phase = "starting"
	} else if bound {
		// A withdrawal may have crossed the start request. Only a host
		// back in the forming stage can configure the session again.
		if m.state.Phase == "starting" && a.hosting && (v.CanConfigure || v.Trio) && v.TeamRevision != 0 {
			m.state.Phase = "setup"
		}
	}
	if round := a.session.TakeRound(); round != nil {
		if err := m.launch(a, round); err != nil {
			m.failed(err)
		}
	}
}
func (m *Menu) launch(a *attempt, r *pregame.Round) error {
	if err := m.checkPairing(a, m.lobby.Snapshot()); err != nil {
		return err
	}
	if err := a.checkRound(r); err != nil {
		return err
	}
	// The guest can send terrain-ready minutes before an Android host
	// releases the round. Freeze the verified pairing only after TakeRound.
	a.ranked.handoff = a.match.ID != ""
	m.state.Status = "Runde wird gestartet …"
	m.emit()
	handoffLimit := 15 * time.Second
	if r.Group != nil {
		size := len(r.Group.Players)
		handoffLimit = max(handoffLimit, groupGuestDelay(size, size-1)+6*time.Second)
	}
	ctx, cancel := context.WithTimeout(m.ctx, handoffLimit)
	defer cancel()
	// Keep the host helper alive long enough to deliver the final reliable
	// message. The PC guest needs the new host application at its first lookup.
	since := time.Now()
	if err := m.o.Controller.CheckNetworkStart(ctx); err != nil {
		return err
	}
	gameHash := sha256.Sum256(r.Game)
	var launched chan watch.Launch
	if a.match.Mode == "bng" {
		launched = make(chan watch.Launch, 1)
		if err := m.o.Controller.ArmNetwork(ctx, a.match.ID, a.profile.Dir(), launched); err != nil {
			return err
		}
	}
	if hold := handoffHold(r); hold > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(hold - time.Since(since)):
		}
	}
	if err := a.peer.CloseForLaunch(); err != nil {
		return err
	}
	a.peer = nil
	a.maps.clear()
	if a.stop != nil {
		a.stop()
	}
	if !a.hosting {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(guestDelay(r) - time.Since(since)):
		}
	}
	if err := m.checkPairing(a, m.lobby.Snapshot()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	release, err := m.o.Controller.BeginNetworkLaunch()
	if err != nil {
		return err
	}
	process, err := a.profile.Launch(r.Game, r.Land)
	release()
	if err != nil {
		return err
	}
	if launched != nil {
		launched <- watch.Launch{PID: process.PID, Created: process.Created, GameHash: gameHash, Exit: process.Exit}
	}
	setup := a.session.Snapshot()
	a.players = a.resultAtLaunch(r, setup, gameHash)
	if a.match.ID == "" {
		if t := r.Trio; t != nil {
			a.players.Trio = true
			a.players.Players = slices.Clone(t.Players[:])
			a.players.lineup = w2file.TrioPlayers{Names: t.Players, Teams: t.Teams, LocalController: t.Controller}
		} else if g := r.Group; g != nil {
			a.players.Trio, a.players.GroupSize = true, len(g.Players)
			a.players.Players, a.players.groupTeams = slices.Clone(g.Players), slices.Clone(g.Teams)
			a.players.localController = g.Controller
		} else {
			a.players.rememberTeams(setup)
		}
	}
	a.process = process
	if a.hosting && a.match.Mode == "roper" {
		if err := m.o.Controller.ManualStarted(a.match.ID); err != nil {
			m.state.Error = err.Error()
		}
	}
	a.waiting = false
	m.state.Playing = a.playingAtLaunch(r, setup)
	a.session = nil
	m.state.Phase = "playing"
	m.state.Status = "Worms 2 läuft. Nach der Runde geht es hier weiter."
	if a.groupPlay() {
		m.state.Status = "Worms 2 läuft auf deinem PC. Prüfe im Spiel, ob alle dabei sind."
	}
	m.emit()
	withdrawn := m.unpublish(a)
	a.afterWithdrawal(m.lobby.Snapshot(), withdrawn)
	// Withdrawing an offer replaces the host's lobby socket. Pin the
	// restored session, never an unrelated reconnect after the game.
	if a.groupPlay() {
		a.returnConnection = a.offer.Connection
		if a.hosting {
			a.returnConnection = m.lobby.Snapshot().Connection
		}
	}
	return nil
}

// Capture the verified portal card at launch. A lobby offer may show only
// the host alias, and Home or the selected room may change before review.
func (a *attempt) resultAtLaunch(r *pregame.Round, setup pregame.Snapshot, gameHash [32]byte) Result {
	p := a.match
	result := Result{Host: r.Host, Guest: r.Guest, Hosting: a.hosting, MatchID: p.ID, gameHash: gameHash,
		Protected: a.offer.Protected, LobbyServer: a.offer.Server, room: a.room, settings: hostSettings(setup)}
	if a.ranked.handoff && p.ID != "" && a.ranked.launch == cardIdentity(p) && p.State == portal.StatePaired &&
		!a.groupPlay() && !setup.Trio && !setup.MultiTeam && setup.Hosting == a.hosting && a.checkRound(r) == nil &&
		strings.EqualFold(setup.Host, r.Host) && strings.EqualFold(setup.Guest, r.Guest) &&
		p.Server == a.offer.Server && p.Room == a.room && strings.TrimSpace(p.Room) != "" && strings.TrimSpace(p.Game) != "" &&
		(p.Mode == "bng" && (!p.AppPaired || !a.hosting) || p.Mode == "roper" && !p.AppPaired) {
		result.MatchGame, result.MatchRoom, result.MatchMode = p.Game, p.Room, p.Mode
		result.rememberTeams(setup)
	}
	return result
}

func readResult(folder string, r Result, exit error) Result {
	if exit != nil {
		r.Reason = "Das Spiel wurde mit einem Fehler beendet."
		return r
	}
	data := filepath.Join(folder, "DATA")
	gs, game, e1 := w2file.ReadFile(filepath.Join(data, "GAME.DAT"))
	ss, stats, e2 := w2file.ReadFile(filepath.Join(data, "STATS.DAT"))
	if e1 != nil || e2 != nil || gs.Size != w2file.GameBytes || ss.Size != w2file.StatsBytes {
		r.Reason = "Keine vollständigen Rundendaten gefunden."
		return r
	}
	time.Sleep(180 * time.Millisecond)
	g2, _, e1 := w2file.ReadFile(filepath.Join(data, "GAME.DAT"))
	s2, _, e2 := w2file.ReadFile(filepath.Join(data, "STATS.DAT"))
	if e1 != nil || e2 != nil || !gs.Same(g2) || !ss.Same(s2) {
		r.Reason = "Die Rundendaten haben sich nach Spielende verändert."
		return r
	}
	p := w2file.Players{Role: w2file.RoleGuest, Host: r.Host, Guest: r.Guest}
	if r.Hosting {
		p.Role = w2file.RoleHost
	}
	if r.MatchID != "" {
		if r.Trio || r.GroupSize != 0 || r.MultiTeam || sha256.Sum256(game) != r.gameHash {
			r.Reason = "Die Daten passen nicht zur gestarteten Portalbegegnung."
			return r
		}
	} else if (r.Trio || r.GroupSize != 0 || r.MultiTeam || r.gameHash != [32]byte{}) && sha256.Sum256(game) != r.gameHash {
		r.Reason = "Die Daten passen nicht zur gestarteten freien Partie."
		return r
	}
	if r.GroupSize != 0 {
		if !r.Trio || r.MultiTeam || r.GroupSize < 4 || r.GroupSize > 6 ||
			r.GroupSize != len(r.Players) || r.GroupSize != len(r.groupTeams) ||
			r.Hosting != (r.localController == 0) || r.Host != r.Players[0] || r.Guest != r.Players[1] {
			r.Reason = "Die Spieler passen nicht zur gestarteten Partie."
			return r
		}
		d := w2file.EvaluateFreeGroupResult(stats, game, r.Players, r.groupTeams, r.localController)
		r.Winner, r.WinningTeam, r.Seconds, r.Teams, r.Reason, r.Draw = d.Winner, d.WinningTeam, d.Seconds, d.Teams, d.Reason, d.Draw
		return r
	}
	if r.Trio {
		p := r.lineup
		if r.MultiTeam || r.Host != p.Names[0] || r.Guest != p.Names[1] || r.Hosting != (p.LocalController == 0) || !slices.Equal(r.Players, p.Names[:]) {
			r.Reason = "Die Spieler passen nicht zur gestarteten Dreierpartie."
			return r
		}
		d := w2file.EvaluateTrioResult(stats, game, p)
		r.Winner, r.WinningTeam, r.Seconds, r.Teams, r.Reason, r.Draw = d.Winner, d.WinningTeam, d.Seconds, d.Teams, d.Reason, d.Draw
		return r
	}
	if r.MultiTeam {
		d := w2file.EvaluateFreeTeams(stats, game, p)
		if len(d.Teams) != 0 {
			var counts [2]int
			for _, side := range d.Teams {
				// EvaluateFreeTeams has already validated both controller IDs.
				counts[side.Controller]++
			}
			if counts != [2]int{2, 2} {
				r.Reason = "Für diese Partie werden genau zwei Teams je Spieler erwartet."
				return r
			}
		}
		r.Winner, r.WinningTeam, r.Seconds, r.Teams, r.Reason = d.Winner, d.WinningTeam, d.Seconds, d.Teams, d.Reason
		r.Draw = d.Draw
		return r
	}
	d := w2file.Decide(w2file.Capture{Game: game, Stats: stats, After: ss, Processes: 1}, p)
	if d.Report == nil {
		r.Reason = d.Detail
		return r
	}
	r.Winner = map[string]string{"android": r.Host, "pc": r.Guest, "draw": "Unentschieden"}[d.Report.Winner]
	r.Draw = d.Report.Winner == "draw"
	r.Seconds = d.Report.Seconds
	r.describeDuel(d, game, stats)
	return r
}
func (m *Menu) finished(exit error) {
	a := m.current
	m.state.Phase = "finishing"
	m.state.Status = "Die Runde wird ausgewertet …"
	m.emit()
	result := readResult(a.profile.Dir(), a.players, exit)

	if a.hosting && a.match.Mode == "roper" {
		m.o.Controller.ManualEnded(a.match.ID)
	}
	if a.match.ID != "" {
		// The watcher may be stabilizing the last write even after process exit.
		for {
			if !m.o.Controller.NetworkObserving(a.match.ID) || m.ctx.Err() != nil {
				break
			}
			select {
			case <-time.After(100 * time.Millisecond):
			case <-m.ctx.Done():
			}
		}
		if m.ctx.Err() == nil {
			m.o.Controller.Refresh()
		}
		m.o.Controller.NetworkPaired("")
	}
	m.unpublish(a)
	if a.groupPlay() {
		result.bindGroupReturn(a, m.lobby.Snapshot())
	} else if a.pair != nil {
		if a.pair.waiting && m.lobby.Snapshot().Connected {
			// Very short games can finish before the first post-withdrawal
			// room update. A failed read only disables the rematch.
			ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
			if err := m.lobby.Refresh(ctx); err != nil {
				a.pair = nil
			}
			cancel()
		}
		result.bindDuelReturn(a, m.lobby.Snapshot())
	}
	m.series = m.series.record(result)
	if v := m.lobby.Snapshot(); !v.Connected && !v.Connecting && !v.Reconnecting {
		nick := a.nickname
		if err := m.lobby.ConnectNation(m.ctx, a.offer.Server, nick, a.nation, a.room); err != nil {
			m.o.Controller.ReleaseLobby()
			m.state.Error = "Die Runde ist beendet. Die Lobby ist noch nicht erreichbar."
		}
	}
	if err := a.profile.Close(); err != nil {
		m.state.Error = roundpc.ErrProfileCleanup.Error()
	}
	m.current = nil
	m.state.MatchID = ""
	m.state.Offer = nil
	m.state.Phase = "idle"
	m.state.Status = ""
	m.state.Result = &result
}
