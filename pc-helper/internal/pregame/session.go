package pregame

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"bngpilot/pc-helper/internal/lobby"
	"bngpilot/pc-helper/internal/w2file"
)

type phase int

const (
	forming phase = iota
	checking
	generating
	waitingLaunch
	launched
	dismissing
	failed
)

type Session struct {
	cfg              Config
	stage            phase
	host, guest      player
	local            []team
	voices           map[string]string
	teams            []team // authoritative confirmation order
	requested        *team
	reopenedChoices  []team // guest choices which crossed an unlock on this connection
	deferredChoice   *team  // one classic guest request waiting for the host to reopen
	doorClosed       bool
	doorRevision     uint32
	edit             teamEditor
	consent          setupConsent
	lastConsent      uint32
	game             []byte
	slots            slots
	options, items   []byte
	level            landscape
	preview, profile string
	maps, profiles   []string
	defaults         []Settings
	labels           map[[32]byte]string
	pilot            setup
	prepared, round  *Round
	notice           string
	failure          error
}

func New(cfg Config) (*Session, error) {
	if cfg.GameFolder == "" || cfg.ID == 0 || cfg.Send == nil || cfg.Generate == nil {
		return nil, errors.New("Die lokale Spielvorbereitung ist unvollständig.")
	}
	if cfg.MultiTeam && (cfg.Ranked || cfg.ManualRoper) {
		return nil, errFreeOnly
	}
	if cfg.MultiTeam && (!w2file.ValidFreeName(cfg.Nickname) || cfg.Opponent != "" && !w2file.ValidFreeName(cfg.Opponent)) {
		return nil, errMultiPlayerName
	}
	if (cfg.Ranked && cfg.ManualRoper) || (!cfg.Hosting || cfg.Ranked || cfg.ManualRoper) && strings.TrimSpace(cfg.Opponent) == "" || strings.EqualFold(cfg.Nickname, cfg.Opponent) {
		return nil, errRoster
	}
	if cfg.Address == "" {
		cfg.Address = "10.0.0.1"
	}
	if !lobby.ValidNation(cfg.Nation) {
		return nil, errors.New("Wähle ein verfügbares Land oder die Standardeinstellung.")
	}
	nation := byte(cfg.Nation)
	if nation == 0 {
		nation = 16 // Preserve the existing Android-compatible pregame default.
	}
	local := player{id: cfg.ID, nation: nation, name: cfg.Nickname, address: cfg.Address}
	hello, err := local.message(guestHello)
	if err != nil {
		return nil, err
	}
	s := &Session{cfg: cfg}
	if s.editable() && cfg.Hosting {
		s.edit.rev = 1
	}
	s.local, err = readTeams(cfg.GameFolder)
	if err != nil {
		return nil, err
	}
	if len(s.local) == 0 {
		return nil, errors.New("Erstelle zuerst ein lokales Team.")
	}
	s.voices = teamVoices(cfg.GameFolder, s.local)
	if cfg.MultiTeam {
		if err := checkMultiTeams(s.local); err != nil {
			return nil, err
		}
	}
	if cfg.ManualRoper {
		s.pilot, err = readRules(cfg.GameFolder, "roper", false)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Ranked {
		s.pilot, err = readPilot(cfg.GameFolder, true)
		if err != nil {
			return nil, err
		}
		if err = s.pilot.level.checkMedia(cfg.GameFolder); err != nil {
			return nil, err
		}
		s.profile = "bng"
	}
	if cfg.Hosting {
		s.host = local
		s.slots = slots{0, 4, 1, 1, 1, 12}
		s.game, err = initialGame()
		if err != nil {
			return nil, err
		}
		if cfg.Ranked {
			s.apply(s.pilot)
		} else {
			s.maps, s.profiles = catalog(cfg.GameFolder)
			if cfg.ManualRoper {
				s.profiles = []string{"roper"}
				if cfg.Settings.Profile == "" {
					cfg.Settings.Profile = "roper"
				}
				if cfg.Settings.Map == "" {
					cfg.Settings.Map = "Gulf"
				}
			}
			p, err := s.readSettings(cfg.Settings)
			if err != nil && cfg.Settings == (Settings{}) {
				// An ordinary game installation may lack the optional Cups1
				// map or pilot profiles. Only the implicit free-play choice
				// can fall back to standard media, never an explicit preset.
				p, err = s.readSettings(Settings{Map: "Gulf", Profile: "free"})
				s.notice = "BnG auf Cups1 ist nicht verfügbar. Für das freie Spiel ist Gulf mit Standardregeln ausgewählt."
			}
			if err != nil {
				return nil, err
			}
			s.apply(p)
			// Resolve only the profiles offered to this host, once per setup.
			// Never read the installation on each chat or readiness update.
			s.defaults = ruleDefaults(cfg.GameFolder, s.profiles)
		}
	} else {
		if !cfg.Ranked {
			// Best-effort label matching, independent of the portal.
			s.pilot.level, _ = loadMap(cfg.GameFolder, pilotMap)
			s.labels = localRules(cfg.GameFolder)
		}
		if err := s.send(0, hello); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Session) send(id uint32, messages ...[]byte) error {
	for _, data := range messages {
		if len(data) < 4 || len(data) > maxMessage {
			return errPacket
		}
		if err := s.cfg.Send(id, data); err != nil {
			return fmt.Errorf("DirectPlay konnte die Nachricht nicht senden: %w", err)
		}
	}
	return nil
}

func (s *Session) fail(err error) error {
	s.stage = failed
	s.failure = err
	s.prepared = nil
	return err
}

func (s *Session) team(id uint32) *team {
	for i := range s.teams {
		if s.teams[i].owner == id {
			return &s.teams[i]
		}
	}
	return nil
}

func (s *Session) complete() bool {
	if s.edit.pending != nil || s.edit.probe != 0 || s.cfg.Hosting && s.edit.key != 0 && s.edit.ack != s.edit.rev {
		return false
	}
	return s.host.id != 0 && s.guest.id != 0 && s.host.id != s.guest.id && len(s.teams) == 2*s.perPlayer() &&
		s.owned(s.host.id) == s.perPlayer() && s.owned(s.guest.id) == s.perPlayer() && s.requested == nil &&
		s.slots[3] >= 1 && s.slots[3] <= 8 && len(s.options) == optionsBytes && len(s.items) == itemBytes &&
		len(s.game) == gameBytes && s.level.valid()
}

func (s *Session) canChoose() bool {
	return s.stage == forming && s.requested == nil && !s.awaitingHandshake() && s.edit.pending == nil && s.owned(s.cfg.ID) < s.perPlayer() &&
		(s.cfg.Hosting || s.guest.id == s.cfg.ID && !s.doorClosed)
}

func (s *Session) canChangeTeam() bool {
	return s.stage == forming && s.cfg.Hosting && !s.cfg.Ranked && !s.cfg.ManualRoper && !s.cfg.MultiTeam &&
		s.guest.id == 0 && len(s.local) > 1 && len(s.teams) == 1 && s.teams[0].owner == s.cfg.ID
}

func (s *Session) Snapshot() Snapshot {
	v := Snapshot{
		Hosting: s.cfg.Hosting, Host: s.host.name, Guest: s.guest.name,
		CanChoose: s.canChoose(), CanChangeTeam: s.canChangeTeam(),
		CanReleaseTeam: s.canRelease(), TeamRevision: s.TeamRevision(),
		CanDismissGuest: s.canDismissGuest(), DismissingGuest: s.stage == dismissing,
		CanSetDoor: s.canSetDoor(), DoorClosed: s.doorClosed, DoorRevision: s.doorRevision,
		CanStart:     s.cfg.Hosting && s.stage == forming && s.complete() && s.guestAgrees(),
		CanConfigure: s.cfg.Hosting && !s.cfg.Ranked && (s.stage == forming || s.stage == dismissing),
		Starting:     s.stage >= checking && s.stage <= launched, Teams: teamNames(s.local),
		Maps: slices.Clone(s.maps), Profiles: slices.Clone(s.profiles), Defaults: slices.Clone(s.defaults),
		Profile: s.profile, Map: s.level.name, MapKey: s.level.key, Preview: s.preview, Worms: int(s.slots[3]),
	}
	s.consentView(&v)
	v.previewChoices(s.local, s.voices)
	if len(s.options) == optionsBytes {
		v.RoundMinutes = int(le.Uint32(s.options))
		v.TurnSeconds = int(le.Uint32(s.options[4:]))
		v.Health = int(le.Uint32(s.options[0x70:]))
	}
	if t := s.team(s.host.id); t != nil {
		v.HostTeam = t.name
	}
	if t := s.team(s.guest.id); t != nil {
		v.GuestTeam = t.name
	}
	if s.cfg.MultiTeam {
		v.MultiTeam = true
		for _, t := range s.teams {
			if t.owner == s.host.id {
				v.HostTeams = append(v.HostTeams, t.name)
			} else if t.owner == s.guest.id {
				v.GuestTeams = append(v.GuestTeams, t.name)
			}
		}
	}
	switch {
	case s.stage == dismissing:
		v.Status = "Warte auf das Verlassen der Partie."
	case s.stage == failed:
		v.Status = s.failure.Error()
	case s.stage == launched:
		v.Status = "Die Runde startet."
	case s.stage == waitingLaunch:
		v.Status = "Karte bereit. Warte auf die Startfreigabe."
	case s.stage == generating:
		v.Status = "Beide Seiten bereiten die Karte vor."
	case s.stage == checking:
		v.Status = "Die Startprüfung läuft."
	case s.notice != "":
		v.Status = s.notice
	case v.ConfirmSetup && (s.consent.pending || s.consent.dirty || s.cfg.Hosting && s.consent.ack != s.consent.rev):
		v.Status = "Beide Seiten gleichen die Spielvorbereitung ab."
	case s.WaitingForTeamReply() && !v.CanChoose:
		v.Status = "Beide Seiten gleichen die Aufstellung ab."
	case s.deferredChoice != nil:
		v.Status = fmt.Sprintf("Bei Freigabe wird das angefragte Team „%s“ übernommen.", s.deferredChoice.name)
	case !s.cfg.Hosting && s.doorClosed && s.requested != nil:
		v.Status = "Deine Teamwahl wartet auf die Freigabe."
	case s.requested != nil:
		v.Status = "Warte auf die Bestätigung der Teamwahl."
	case s.cfg.Hosting && s.guest.id == 0:
		v.Status = "Warte auf einen Gast."
		if s.cfg.Opponent != "" {
			v.Status = "Warte auf " + s.cfg.Opponent + "."
		}
	case !s.cfg.Hosting && s.guest.id == 0:
		v.Status = "Warte auf die Einstellungen des Gastgebers."
	case v.MultiTeam && v.CanChoose:
		v.Status = "Wähle dein nächstes freies Team."
	case v.CanChoose:
		v.Status = "Wähle dein Team aus."
	case v.MultiTeam && len(v.GuestTeams) < 2:
		v.Status = "Der Gast wählt seine Teams."
	case v.MultiTeam && len(v.HostTeams) < 2:
		v.Status = "Der Gastgeber wählt seine Teams."
	case v.MultiTeam && v.CanStart:
		v.Status = "Alle vier Teams stehen fest."
	case v.GuestTeam == "" && s.doorClosed:
		v.Status = "Die Teamwahl für den Gast ist gesperrt."
	case v.GuestTeam == "":
		v.Status = "Der Gast wählt sein Team."
	case v.HostTeam == "":
		v.Status = "Der Gastgeber wählt sein Team."
	case v.ConfirmSetup && !v.GuestReady && s.cfg.Hosting:
		v.Status = "Warte auf die Bereitschaft des Gasts."
	case v.ConfirmSetup && !v.GuestReady:
		v.Status = "Prüfe Teams, Karte und Regeln und melde dich bereit."
	case v.CanStart:
		v.Status = "Beide Teams stehen fest."
	default:
		v.Status = "Warte auf den Start durch den Gastgeber."
	}
	return v
}

// ChooseTeam accepts one of the saved teams from this session's initial
// snapshot. A guest's request only becomes authoritative on confirmation.
func (s *Session) ChooseTeam(index int) error {
	if !s.canChoose() || index < 0 || index >= len(s.local) {
		return errors.New("Das Team kann gerade nicht gewählt werden.")
	}
	t := s.local[index]
	t.owner = s.cfg.ID
	if s.cfg.MultiTeam && !w2file.ValidFreeName(t.name) {
		return errMultiTeamName
	}
	if s.cfg.MultiTeam && s.teamNamed(t.name) != nil {
		return fmt.Errorf("„%s“ ist schon belegt. Wähle ein anderes Team.", t.name)
	}
	if s.edit.key != 0 {
		return s.editLocal(change{editAdd, t})
	}
	s.notice = ""
	if s.cfg.Hosting {
		if err := s.addTeam(t); err != nil {
			return s.fail(err)
		}
	} else {
		req, err := t.message(teamRequest)
		if err != nil {
			return err
		}
		if err := s.send(s.host.id, req); err != nil {
			return s.fail(err)
		}
		s.requested = &t
	}
	return nil
}

// ChangeTeam replaces the free host's local selection while the guest seat
// is vacant. The original protocol confirms additions, not replacements.
// The next guest learns the current team exactly once through welcome.
func (s *Session) ChangeTeam(index int) error {
	if !s.canChangeTeam() || index < 0 || index >= len(s.local) {
		return errors.New("Das Team kann gerade nicht gewechselt werden.")
	}
	t := s.local[index]
	t.owner = s.cfg.ID
	s.teams[0] = t
	if s.editable() {
		s.edit.rev++
	}
	return nil
}

func (s *Session) addTeam(t team) error {
	if t.owner == 0 || s.owned(t.owner) >= s.perPlayer() || len(s.teams) >= 2*s.perPlayer() {
		return errRoster
	}
	data, err := t.message(teamAdded)
	if err != nil {
		return err
	}
	if s.guest.id != 0 {
		if t.owner == s.guest.id && s.team(t.owner) == nil {
			s.slots[5] = 11
			if err := s.send(t.owner, signal(activateComputer, t.owner)); err != nil {
				return err
			}
		}
		if err := s.send(s.guest.id, data, s.slots.message()); err != nil {
			return err
		}
	}
	s.teams = append(s.teams, t)
	if s.editable() && s.cfg.Hosting {
		s.edit.rev++
	}
	return nil
}

func (s *Session) settingsPackets() [][]byte {
	return [][]byte{s.slots.message(), payload(weaponSettings, s.items), payload(optionSettings, s.options), s.level.wire}
}

func (s *Session) welcome(p player) error {
	list, err := hostRoster(s.host, s.game)
	if err != nil {
		return err
	}
	joined, err := p.message(playerAdded)
	if err != nil {
		return err
	}
	s.game = bytes.Clone(list[8 : 8+gameBytes])
	messages := [][]byte{list}
	messages = append(messages, s.settingsPackets()...)
	messages = append(messages, signal(23, 0), joined, signal(16, 0))
	for _, t := range s.teams {
		if t.owner != s.host.id {
			return errRoster
		}
		record, err := t.message(teamAdded)
		if err != nil {
			return err
		}
		messages = append(messages, record, s.slots.message())
	}
	if err := s.send(p.id, messages...); err != nil {
		return err
	}
	s.guest = p
	if s.tracksGuest() {
		s.advanceDoor(false)
	}
	if s.editable() {
		s.edit.rev++
	}
	s.notice = ""
	return nil
}

// Receive accepts one decoded DirectPlay event. Sender zero is reserved for
// system messages. An error ends this attempt, allowing the owner to close
// DirectPlay and return to the lobby without launching a partial round.
func (s *Session) Receive(sender uint32, data []byte) error {
	if s.stage == failed {
		return s.failure
	}
	if s.stage == launched || sender == s.cfg.ID {
		return nil
	}
	if len(data) < 4 || len(data) > maxMessage {
		return s.fail(errPacket)
	}
	kind := le.Uint32(data)
	var err error
	switch {
	case sender == 0:
		err = s.system(kind, data)
	case s.stage == dismissing:
		return nil
	case kind == dismissSupported || kind == dismissRequest:
		err = s.receiveDismissal(sender, kind, data)
	case s.cfg.Hosting:
		err = s.fromGuest(sender, kind, data)
	default:
		err = s.fromHost(sender, kind, data)
	}
	if err != nil {
		return s.fail(err)
	}
	return nil
}

func (s *Session) system(kind uint32, data []byte) error {
	switch kind {
	case 0x31:
		return errors.New("Die DirectPlay-Verbindung wurde getrennt.")
	case 5:
		if len(data) < 12 {
			return errPacket
		}
		if le.Uint32(data[4:]) != 1 {
			return nil
		}
		removed := le.Uint32(data[8:])
		if removed == 0 {
			return nil
		}
		if !s.cfg.Hosting && removed == s.host.id {
			return errors.New("Der Gastgeber hat die Vorbereitung verlassen.")
		}
		if s.cfg.Hosting && removed == s.guest.id {
			if s.stage == dismissing {
				s.stage = forming
			}
			if s.stage != forming {
				return errors.New("Der Gast hat die Startprüfung verlassen.")
			}
			s.teams = slices.DeleteFunc(s.teams, func(t team) bool { return t.owner == removed })
			s.guest = player{}
			s.deferredChoice = nil
			if s.tracksGuest() {
				s.advanceDoor(false)
			}
			s.edit = teamEditor{rev: s.edit.rev + 1}
			s.consent = setupConsent{}
			s.slots[5] = 12
			s.notice = ""
		}
	}
	return nil
}

func (s *Session) fromGuest(sender, kind uint32, data []byte) error {
	if s.guest.id == 0 {
		if kind != guestHello || s.stage != forming {
			return nil
		}
		p, err := decodePlayer(data)
		if err != nil {
			return err
		}
		if s.cfg.MultiTeam && !w2file.ValidFreeName(p.name) {
			return errMultiPlayerName
		}
		if p.id != sender || strings.EqualFold(p.name, s.host.name) ||
			(s.cfg.Opponent != "" && !strings.EqualFold(p.name, s.cfg.Opponent)) {
			s.notice = "Spielername stimmt nicht mit der Begegnung überein. Warte auf den vereinbarten Gast."
			return nil
		}
		return s.welcome(p)
	}
	if sender != s.guest.id {
		return nil
	}
	if kind >= consentProbe && kind <= chatLine {
		return s.receiveConsent(kind, data)
	}
	if kind >= editProbe && kind <= editCheckAck {
		return s.editFromGuest(kind, data)
	}
	if s.edit.key != 0 && (kind == teamRequest || kind == startCheckAck) {
		return nil
	}
	switch kind {
	case teamRequest:
		if s.stage != forming || s.deferredChoice != nil || s.owned(sender) >= s.perPlayer() {
			return nil
		}
		t, err := s.incomingTeam(data)
		if err != nil {
			return err
		}
		if t.owner != sender {
			return errRoster
		}
		if s.doorClosed {
			// Older clients ignore 15 and wait for an ordinary confirmation.
			// Keep only the first validated request for this exact peer.
			s.deferredChoice = &t
			return nil
		}
		if s.cfg.MultiTeam && s.teamNamed(t.name) != nil {
			return s.send(sender, signal(teamInUse, sender))
		}
		return s.addTeam(t)
	case startCheckAck:
		if s.stage != checking {
			return nil
		}
		if len(data) != 8 || le.Uint32(data[4:]) != sender {
			return errPacket
		}
		return s.afterStartAck()
	case terrainReady:
		if s.stage != waitingLaunch {
			return nil
		}
		if err := s.verifyMessage(data, 8); err != nil {
			return err
		}
		if le.Uint32(data[4:]) != sender {
			return errPacket
		}
		msg, err := launchMessage()
		if err != nil {
			return err
		}
		if err := s.send(sender, s.checkedMessage(msg)); err != nil {
			return err
		}
		s.launch()
	}
	return nil
}

func (s *Session) fromHost(sender, kind uint32, data []byte) error {
	if s.host.id == 0 && kind != roster || s.host.id != 0 && sender != s.host.id {
		return nil
	}
	if kind >= consentProbe && kind <= chatLine {
		return s.receiveConsent(kind, data)
	}
	if kind >= editProbe && kind <= editCheckAck {
		return s.editFromHost(kind, data)
	}
	if s.edit.key != 0 && (kind == teamAdded || kind == teamInUse || kind == startCheck) {
		return nil
	}
	if kind == teamRemoved || kind == guestDismissed {
		return s.classicRemoval(kind, data)
	}
	if s.stage != forming {
		switch kind {
		case generateTerrain:
			if s.stage != checking {
				return nil
			}
			if len(data) != 8 {
				return errPacket
			}
			if err := s.generate(); err != nil {
				return err
			}
			return s.send(sender, s.checkedMessage(signal(terrainReady, s.cfg.ID)))
		case roundLaunch:
			if s.stage != waitingLaunch {
				return nil
			}
			if err := s.verifyMessage(data, 20); err != nil {
				return err
			}
			s.launch()
		case roster, teamAdded, slotState, weaponSettings, optionSettings, landscapePreview:
			return errors.New("Die Einstellungen wurden während der Startprüfung geändert.")
		}
		return nil
	}
	switch kind {
	case roster:
		game, host, first, err := decodeRoster(data, sender, s.cfg.Opponent)
		if err != nil {
			return err
		}
		if s.cfg.MultiTeam && first != nil || s.host.id != 0 && !bytes.Equal(game, s.game) {
			return errRoster
		}
		s.host = host
		s.game = game
		if first != nil && len(s.teams) == 0 {
			s.teams = append(s.teams, *first)
		}
	case playerAdded:
		p, err := decodePlayer(data)
		if err != nil {
			return err
		}
		if p.id != s.cfg.ID || !strings.EqualFold(p.name, s.cfg.Nickname) {
			return errRoster
		}
		s.guest = p
		return s.probeTeamEdit()
	case closeDoor, openDoor:
		// The welcome also contains kind 16, with a second DWORD.
		// A user action consists of the kind alone.
		if len(data) == 4 && s.supportsDoor() && s.guest.id == s.cfg.ID {
			if kind == openDoor && s.doorClosed {
				// Guest requests and host control messages are ordered only
				// within their own direction. A request may reach the host
				// after the unlock. Permit retry but remember exactly the
				// local teams already sent, bounded by the local library.
				if s.requested != nil && !slices.Contains(s.reopenedChoices, *s.requested) {
					s.reopenedChoices = append(s.reopenedChoices, *s.requested)
				}
				s.requested = nil
			}
			s.doorClosed = kind == closeDoor
		}
	case teamInUse:
		// The classic host can refuse a request without disconnecting the
		// guest. Only release a pending duplicate. A late reply must never
		// revoke the next selection or change an already confirmed roster.
		if s.requested == nil {
			return nil
		}
		host := s.teamNamed(s.requested.name)
		if host == nil || host.owner != s.host.id {
			return nil
		}
		if len(data) != 8 {
			return errPacket
		}
		s.requested = nil
		s.notice = fmt.Sprintf("„%s“ ist schon belegt. Wähle ein anderes Team.", host.name)
	case teamAdded:
		t, err := s.incomingTeam(data)
		if err != nil {
			return err
		}
		if s.cfg.MultiTeam {
			return s.acceptExtraTeam(t)
		}
		if old := s.team(t.owner); old != nil {
			if old.name != t.name || old.worms != t.worms || old.speech != t.speech {
				return errRoster
			}
			return nil
		}
		if t.owner == s.cfg.ID {
			if s.requested == nil || s.requested.name != t.name || s.requested.worms != t.worms {
				if !slices.Contains(s.reopenedChoices, t) {
					return errRoster
				}
				if s.requested != nil {
					s.notice = fmt.Sprintf("Der Gastgeber hat deine frühere Wahl „%s“ bestätigt.", t.name)
				}
			}
			s.reopenedChoices = nil
			s.requested = nil
		} else if t.owner != s.host.id {
			return errRoster
		}
		s.teams = append(s.teams, t)
	case slotState:
		fields, err := decodeSlots(data)
		if err != nil {
			return err
		}
		if s.cfg.MultiTeam && fields[3] > 4 {
			return errFourSize
		}
		s.slots = fields
		return s.setupChanged()
	case weaponSettings:
		if len(data) != itemBytes+4 {
			return errPacket
		}
		s.items = bytes.Clone(data[4:])
		s.updateLabel()
		return s.setupChanged()
	case optionSettings:
		if err := checkOptions(data[4:]); err != nil {
			return err
		}
		s.options = bytes.Clone(data[4:])
		s.updateLabel()
		return s.setupChanged()
	case landscapePreview:
		l, err := decodeLandscape(data)
		if err != nil {
			return err
		}
		if err := l.checkMedia(s.cfg.GameFolder); err != nil {
			return err
		}
		if s.pilot.level.name != "" && s.pilot.level.same(l.Terrain) {
			l.name = s.pilot.level.name
		} else if len(l.Grafitti) > 0 {
			l.name = "Eigene Karte · " + l.Theme
		}
		s.level = l
		s.preview = preview(l.Terrain)
		return s.setupChanged()
	case startCheck:
		if len(data) != 8 || !s.complete() {
			return errRoster
		}
		if err := s.validateRules(); err != nil {
			return err
		}
		s.stage = checking
		return s.send(sender, signal(startCheckAck, s.cfg.ID))
	}
	return nil
}

// WaitingForLaunch only becomes true after the peer has participated in the
// start check and local generation has produced a validated round.
func (s *Session) WaitingForLaunch() bool {
	return s.stage == waitingLaunch && s.prepared != nil
}

// Start initiates the original automatic technical readiness check. It is
// deliberately separate from merely selecting a team or listing a game.
func (s *Session) Start() error {
	if !s.cfg.Hosting || s.stage != forming || !s.complete() || !s.guestAgrees() {
		return errors.New("Die Aufstellung ist noch nicht startbereit.")
	}
	if err := s.validateRules(); err != nil {
		return err
	}
	s.stage = checking
	if s.edit.key != 0 {
		if err := s.sendProof(s.guest.id, editCheck); err != nil {
			return s.fail(err)
		}
		return nil
	}
	if err := s.send(s.guest.id, signal(startCheck, 0)); err != nil {
		return s.fail(err)
	}
	return nil
}

func (s *Session) afterStartAck() error {
	if err := s.send(s.guest.id, signal(generateTerrain, 0)); err != nil {
		return err
	}
	return s.generate()
}

func (s *Session) generate() error {
	s.stage = generating
	game, err := s.prepareGame()
	if err != nil {
		return err
	}
	t := s.level.Terrain
	t.Grafitti = bytes.Clone(t.Grafitti)
	land, err := s.cfg.Generate(t)
	if err != nil {
		return err
	}
	if len(land) < 16 || len(land) > 64<<20 || string(land[:4]) != "LND\x1a" {
		return errLevel
	}
	s.prepared = &Round{Game: game, Land: land, Hosting: s.cfg.Hosting, Host: s.host.name, Guest: s.guest.name}
	s.stage = waitingLaunch
	return nil
}

func (s *Session) launch() {
	s.round, s.prepared = s.prepared, nil
	s.stage = launched
}

// TakeRound consumes the sole launch authorization. A disconnected or
// superseded attempt should simply be dropped by its owner.
func (s *Session) TakeRound() *Round {
	r := s.round
	s.round = nil
	return r
}
