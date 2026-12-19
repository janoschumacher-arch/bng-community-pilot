package pregame

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"bngpilot/pc-helper/internal/lobby"
)

// Trio coordinates a free DirectPlay session for three or more participants.
// Each session size uses its own application GUID. The owner serializes calls
// as in Session. Only the initial guest hello uses broadcast.
type Trio struct {
	cfg       Config
	local     player
	choices   []team
	voices    map[string]string
	terrain   Terrain
	preset    [sha256.Size]byte
	key       [16]byte
	nonce     [16]byte
	seed      uint32
	seats     []player
	seat      int
	observed  []player // Guests whose broadcasts reached this client.
	named     bool
	proof     [][sha256.Size]byte
	joined    []bool
	confirmed []bool
	listHash  [sha256.Size]byte
	core      *trioSession
	open      bool
	readyRev  uint32
	votes     []uint32
	voting    bool
	failure   error
}

var (
	errTrioLost  = errors.New("Ein Spieler hat die Aufstellung verlassen. Eröffnet eine neue Partie.")
	errTrioFixed = errors.New("Diese Funktion steht in dieser freien Partie nicht zur Verfügung.")
)

func NewTrio(cfg Config) (*Trio, error) {
	return newGroup(cfg, 3)
}

// NewGroup prepares a free game with one team per controller. The transport
// must already have confirmed this exact size before the initial hello.
func NewGroup(cfg Config, size int) (*Trio, error) {
	if size < 4 || size > gameMaxTeams {
		return nil, errTrioRoster
	}
	return newGroup(cfg, size)
}

func newGroup(cfg Config, size int) (*Trio, error) {
	if cfg.Ranked || cfg.ManualRoper || cfg.MultiTeam || cfg.TeamEdit || cfg.ConfirmSetup ||
		cfg.Address != "" || cfg.Settings != (Settings{}) || !filepath.IsAbs(cfg.GameFolder) ||
		cfg.Send == nil || cfg.Generate == nil || !lobby.ValidNation(cfg.Nation) ||
		cfg.Hosting != (cfg.Opponent == "") || strings.EqualFold(cfg.Nickname, cfg.Opponent) {
		return nil, errTrioRoster
	}
	nation := byte(cfg.Nation)
	if nation == 0 {
		nation = 16
	}
	s := &Trio{
		cfg: cfg, seat: -1, local: player{cfg.ID, nation, cfg.Nickname, cfg.Nickname},
		seats: make([]player, size), proof: make([][sha256.Size]byte, size),
		joined: make([]bool, size), confirmed: make([]bool, size), votes: make([]uint32, size),
	}
	if !validTrioPlayer(s.local) || !cfg.Hosting && !validTrioAlias(cfg.Opponent) {
		return nil, errTrioRoster
	}
	choices, err := readTeams(cfg.GameFolder)
	if err != nil {
		return nil, err
	}
	if len(choices) == 0 {
		return nil, errTeam
	}
	s.choices = choices
	s.voices = teamVoices(cfg.GameFolder, choices)
	base := &Session{cfg: cfg}
	base.maps, base.profiles = catalog(cfg.GameFolder)
	rules, err := base.readSettings(trioSettings())
	if err != nil {
		return nil, err
	}
	s.terrain = rules.level.Terrain
	h := sha256.New()
	h.Write(rules.options)
	h.Write(rules.items)
	h.Write(rules.level.wire)
	s.preset = [sha256.Size]byte(h.Sum(nil))
	if cfg.Hosting {
		s.seat, s.seats[0], s.joined[0] = 0, s.local, true
		if _, err := rand.Read(s.key[:]); err != nil {
			return nil, err
		}
		var seed [4]byte
		if _, err := rand.Read(seed[:]); err != nil {
			return nil, err
		}
		s.seed = le.Uint32(seed[:])
	} else {
		if _, err := rand.Read(s.nonce[:]); err != nil {
			return nil, err
		}
		if err := s.sendHello(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Trio) fail(err error) error {
	if err != nil && s.failure == nil {
		s.failure = err
		if s.core != nil {
			s.core.stopped = true
			s.core.prepared = nil
		}
	}
	return s.failure
}

// Failure reports an irreversible protocol, transport or generation error.
// Ordinary stale clicks and rejected local selections leave the session usable.
func (s *Trio) Failure() error { return s.failure }

func (s *Trio) PreviewTerrain() (Terrain, bool) {
	if s.failure != nil {
		return Terrain{}, false
	}
	return s.terrain.CloneForPreview()
}

func (s *Trio) TeamRevision() uint32 {
	if !s.open || s.failure != nil {
		return 0
	}
	return s.core.revision
}

func (s *Trio) WaitingForTeamReply() bool {
	if s.failure != nil {
		return false
	}
	if s.open {
		return s.core.pending || s.voting
	}
	if s.core != nil {
		return true // all seats filled, final roster proof pending
	}
	if !s.cfg.Hosting {
		return s.seat < 0 || !s.joined[s.seat]
	}
	for i, p := range s.seats {
		if p.id != 0 && !s.joined[i] {
			return true
		}
	}
	return false // an unoccupied seat is never a technical timeout
}

func (s *Trio) WaitingForLaunch() bool {
	return s.failure == nil && s.open && s.core.sealed && !s.core.released
}

func (s *Trio) editable() bool {
	return s.open && s.failure == nil && !s.core.pending && !s.voting && !s.core.sealed
}

func (s *Trio) Snapshot() Snapshot {
	fixed := trioSettings()
	v := Snapshot{
		Trio: true, ConfirmSetup: true, Seat: s.seat, Seats: make([]TrioSeat, len(s.seats)),
		Hosting: s.cfg.Hosting, Teams: teamNames(s.choices), Profile: fixed.Profile,
		Map: strings.TrimSuffix(fixed.Map, filepath.Ext(fixed.Map)), MapKey: fixed.Map, Worms: fixed.Worms,
		Health: fixed.Health, TurnSeconds: fixed.TurnSeconds, RoundMinutes: fixed.RoundMinutes,
		TeamRevision: s.TeamRevision(), ReadyRevision: s.readyRev,
	}
	if len(s.seats) > 3 {
		v.GroupSize = len(s.seats)
	}
	for i, p := range s.seats {
		v.Seats[i].Name = p.name
		if s.open {
			v.Seats[i].Team = s.core.teams[i].name
			v.Seats[i].Ready = s.failure == nil && !(s.voting && i == s.seat) && s.core.approval[i] != [sha256.Size]byte{}
		}
	}
	v.Host, v.Guest = v.Seats[0].Name, v.Seats[1].Name
	v.HostTeam, v.GuestTeam = v.Seats[0].Team, v.Seats[1].Team
	if s.open {
		v.Starting = s.failure == nil && s.core.sealed
		v.Seats[0].Ready = v.Starting
		v.CanChoose = s.editable() && s.core.teams[s.seat].owner == 0
		v.CanReleaseTeam = s.editable() && s.core.teams[s.seat].owner == s.cfg.ID
		if s.cfg.Hosting {
			v.GuestReady = s.core.guestsApproved([sha256.Size]byte{})
			v.CanStart = s.editable() && s.core.complete() && v.GuestReady
		} else {
			v.GuestReady = v.Seats[s.seat].Ready
			v.CanReady = s.editable() && s.core.complete()
		}
	}
	switch {
	case s.failure != nil:
		v.Status = s.failure.Error()
	case v.Starting:
		v.Status = "Die Startprüfung für alle Spieler läuft."
	case s.WaitingForTeamReply():
		v.Status = "Die Aufstellung wird abgeglichen."
	case !s.open:
		v.Status = "Warte auf weitere Spieler."
	case v.CanChoose:
		v.Status = "Wähle ein freies Team."
	case !s.core.complete():
		v.Status = "Warte auf die übrigen Teams."
	case v.CanStart:
		v.Status = "Alle Gäste sind bereit."
	case v.CanReady && !v.GuestReady:
		v.Status = "Prüfe die Aufstellung und bestätige deine Bereitschaft."
	case v.Hosting:
		v.Status = "Warte auf die Bereitschaft aller Gäste."
	default:
		v.Status = "Warte auf den Start durch den Gastgeber."
	}
	v.previewChoices(s.choices, s.voices)
	return v
}

func (s *Trio) ChangeTeam(int) error          { return errTrioFixed }
func (s *Trio) Configure(Settings) error      { return errTrioFixed }
func (s *Trio) SendChat(uint32, string) error { return errTrioFixed }

func (s *Trio) ChooseTeam(index int) error {
	if !s.editable() || s.core.teams[s.seat].owner != 0 || index < 0 || index >= len(s.choices) {
		return errTrioPhase
	}
	if !validTrioTeam(s.choices[index]) {
		return errTeam
	}
	return s.pick(index)
}

func (s *Trio) ReleaseTeam(name string) error {
	if !s.editable() || name == "" || s.core.teams[s.seat].name != name {
		return errTrioPhase
	}
	return s.pick(-1)
}

func (s *Trio) pick(index int) error {
	rev := s.core.revision
	if err := s.core.choose(rev, index); err != nil {
		if s.core.stopped {
			return s.fail(err)
		}
		return err
	}
	return s.afterBoard(rev)
}

func (s *Trio) SetReady(revision uint32, ready bool) error {
	if !s.editable() || s.cfg.Hosting || s.readyRev != revision || !s.core.complete() ||
		(s.core.approval[s.seat] != [sha256.Size]byte{}) == ready {
		return errTrioPhase
	}
	if err := s.core.ready(s.core.revision, ready); err != nil {
		return s.fail(err)
	}
	s.voting = true
	return nil
}

func (s *Trio) Start() error {
	if !s.Snapshot().CanStart {
		return errTrioPhase
	}
	return s.fail(s.core.start(s.core.revision))
}

func (s *Trio) TakeRound() *Round {
	if !s.open || s.failure != nil {
		return nil
	}
	r := s.core.take()
	if r == nil {
		return nil
	}
	result := &Round{Game: r.Game, Land: r.Land, Host: r.Players[0], Guest: r.Players[1], Hosting: s.cfg.Hosting}
	if len(s.seats) == 3 {
		result.Trio = &TrioRound{
			Game: r.Game, Land: r.Land, Players: [3]string(r.Players), Teams: [3]string(r.Teams),
			Controller: r.Controller, Digest: r.Digest,
		}
	} else {
		result.Group = r
	}
	return result
}

// DirectPlay sends only fixed-size, pointer-free system records. Once all
// launch acknowledgements and the release arrived, normal teardown is safe.
func (s *Trio) System(b []byte) error {
	if s.failure != nil || s.core != nil && s.core.released {
		return s.failure
	}
	if len(b) < 4 {
		return s.fail(errPacket)
	}
	switch le.Uint32(b) {
	case 0x31, 0x101: // session lost, or host migration
		return s.fail(errTrioLost)
	case 3, 5:
		if len(b) != 12 {
			return s.fail(errPacket)
		}
		if le.Uint32(b) == 5 && le.Uint32(b[4:]) == 1 {
			id := le.Uint32(b[8:])
			if id != 0 && (id == s.cfg.ID || s.sawSender(id) || slices.ContainsFunc(s.seats, func(p player) bool { return p.id == id })) {
				return s.fail(errTrioLost)
			}
		}
		return nil
	default:
		return s.fail(errPacket)
	}
}

// Receive supports transports that already enforce sender identity.
// Native callers use ReceiveNamed for the additional DirectPlay check.
func (s *Trio) Receive(sender uint32, data []byte) error {
	if sender == 0 {
		return s.System(data)
	}
	if s.named {
		return s.fail(errTrioRoster)
	}
	return s.receive(sender, "", data)
}

func (s *Trio) ReceiveNamed(sender uint32, name string, data []byte) error {
	if sender == 0 || !validTrioAlias(name) {
		return s.fail(errTrioRoster)
	}
	s.named = true
	return s.receive(sender, name, data)
}

func (s *Trio) receive(sender uint32, name string, b []byte) error {
	if s.failure != nil {
		return s.failure
	}
	if sender == s.cfg.ID || sender == ^uint32(0) || len(b) < 4 || len(b) > maxMessage {
		return s.fail(errPacket)
	}
	kind := le.Uint32(b)
	if kind == trioHello {
		return s.fail(s.hello(sender, name, b))
	}
	if kind == trioInvite && !s.cfg.Hosting && s.seat == -1 {
		return s.fail(s.invite(sender, name, b))
	}
	pos := slices.IndexFunc(s.seats[:], func(p player) bool { return p.id == sender })
	if pos < 0 || name != "" && s.seats[pos].name != name || !s.cfg.Hosting && pos != 0 ||
		len(b) < 20 || !bytes.Equal(b[4:20], s.key[:]) {
		return s.fail(errTrioRoster)
	}
	if !s.open {
		return s.fail(s.admit(pos, kind, b[20:]))
	}
	return s.fail(s.receiveSetup(pos, kind, b))
}
