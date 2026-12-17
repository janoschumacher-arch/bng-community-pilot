package pregame

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
)

// Once the endpoints are identified, exchange teams and start checks only
// with the agreed roster. Losing any allocated seat aborts the session.
const (
	trioPick uint32 = 0x424e3301 + iota
	trioBoard
	trioReady
	trioCheck
	trioAck
	trioRelease
	trioHeader = 4 + 16 + 4
)

var errTrioPhase = errors.New("Diese Aufstellung ist nicht mehr aktuell.")

type trioSession struct {
	cfg                                Config
	seats                              []player
	local                              int
	choices                            []team
	teams                              []team
	key                                [16]byte
	seed, revision                     uint32
	approval                           [][sha256.Size]byte
	prepared                           *GroupRound
	request                            team
	pending, sealed, released, stopped bool
	checked                            []bool
}

func newTrioSession(cfg Config, seats []player, key [16]byte, seed uint32) (*trioSession, error) {
	if cfg.Ranked || cfg.ManualRoper || cfg.MultiTeam || cfg.TeamEdit || cfg.ConfirmSetup ||
		cfg.Send == nil || cfg.Generate == nil || key == [16]byte{} || cfg.Settings != (Settings{}) {
		return nil, errTrioRoster
	}
	idx, err := groupController(cfg, seats)
	if err != nil {
		return nil, err
	}
	choices, err := readTeams(cfg.GameFolder)
	if err != nil {
		return nil, err
	}
	return &trioSession{
		cfg: cfg, seats: slices.Clone(seats), key: key, seed: seed, revision: 1, local: idx, choices: choices,
		teams: make([]team, len(seats)), approval: make([][sha256.Size]byte, len(seats)), checked: make([]bool, len(seats)),
	}, nil
}

func (s *trioSession) message(kind uint32, data []byte) []byte {
	b := packet(kind, trioHeader)
	copy(b[4:20], s.key[:])
	le.PutUint32(b[20:24], s.revision)
	return append(b, data...)
}

func (s *trioSession) emit(to int, kind uint32, data []byte) error {
	if s.stopped || s.released || to < 0 || to >= len(s.seats) || to == s.local || kind == trioRelease {
		return errTrioPhase
	}
	if err := s.cfg.Send(s.seats[to].id, s.message(kind, data)); err != nil {
		s.stopped = true
		return err
	}
	return nil
}
func (s *trioSession) publish(kind uint32, data []byte) error {
	for seat := 1; seat < len(s.seats); seat++ {
		if err := s.emit(seat, kind, data); err != nil {
			return err
		}
	}
	return nil
}

// These records are in controller order. A vacant slot is all zero.
func trioRosterBytes(teams []team) ([]byte, error) {
	out := make([]byte, teamBytes*len(teams))
	for i, t := range teams {
		if t == (team{}) {
			continue
		}
		if t.owner == 0 {
			return nil, errTeam
		}
		for _, other := range teams[:i] {
			if strings.EqualFold(t.name, other.name) {
				return nil, errTeam
			}
		}
		b, err := t.message(teamAdded)
		if err != nil {
			return nil, err
		}
		copy(out[i*teamBytes:], b)
	}
	return out, nil
}

func (s *trioSession) complete() bool {
	for i, t := range s.teams {
		if t.owner != s.seats[i].id {
			return false
		}
	}
	return true
}

// Selecting -1 releases exactly this player's slot. Only the host writes
// the next board. A peer never infers a new owner from packet order.
func (s *trioSession) choose(rev uint32, index int) error {
	if s.stopped || s.released || s.sealed || s.pending || rev != s.revision || index < -1 || index >= len(s.choices) {
		return errTrioPhase
	}
	var selected team
	if index >= 0 {
		selected = s.choices[index]
		selected.owner = s.cfg.ID
	}
	next := slices.Clone(s.teams)
	if next[s.local] == selected {
		return errTeam
	}
	next[s.local] = selected
	b, err := trioRosterBytes(next)
	if err != nil {
		return err
	}
	if s.local == 0 {
		return s.change(next)
	}
	s.request = selected
	s.pending = true
	return s.emit(0, trioPick, b[teamBytes*s.local:teamBytes*(s.local+1)])
}

func (s *trioSession) change(next []team) error {
	if slices.Equal(next, s.teams) || s.revision == ^uint32(0) {
		return errTrioPhase
	}
	b, err := trioRosterBytes(next)
	if err != nil {
		return err
	}
	s.reset(next)
	return s.publish(trioBoard, b)
}
func (s *trioSession) reset(next []team) {
	s.teams = next
	s.revision++
	clear(s.approval)
	s.prepared = nil
	s.request = team{}
	s.pending = false
}

func (s *trioSession) prepare() ([sha256.Size]byte, error) {
	if s.prepared == nil {
		r, err := prepareGroupRound(s.cfg, s.seats, s.teams, s.seed)
		if err != nil {
			return [sha256.Size]byte{}, err
		}
		s.prepared = r
	}
	h := sha256.New()
	h.Write(s.key[:])
	h.Write(le.AppendUint32(nil, s.revision))
	h.Write(le.AppendUint32(nil, s.seed))
	for _, p := range s.seats {
		b, _ := p.message(playerAdded)
		h.Write(b)
	}
	b, err := trioRosterBytes(s.teams)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	h.Write(b)
	h.Write(s.prepared.Digest[:])
	return [sha256.Size]byte(h.Sum(nil)), nil
}

// Each guest explicitly approves the bytes they generated. The host
// must produce the same digest before asking for a final acknowledgement.
func (s *trioSession) ready(rev uint32, on bool) error {
	if s.local == 0 || s.stopped || s.released || s.sealed || s.pending || !s.complete() || rev != s.revision {
		return errTrioPhase
	}
	var d [sha256.Size]byte
	if on {
		var err error
		d, err = s.prepare()
		if err != nil {
			return err
		}
	}
	if s.approval[s.local] == d {
		return errTrioPhase
	}
	s.approval[s.local] = d
	return s.emit(0, trioReady, d[:])
}
func (s *trioSession) start(rev uint32) error {
	if s.local != 0 || s.stopped || s.released || s.sealed || !s.complete() || rev != s.revision ||
		!s.guestsApproved([sha256.Size]byte{}) {
		return errTrioPhase
	}
	d, err := s.prepare()
	if err != nil {
		return err
	}
	if !s.guestsApproved(d) {
		s.stopped = true
		return errSetupMismatch
	}
	s.sealed = true
	s.approval[0] = d
	return s.publish(trioCheck, d[:])
}

// A zero digest checks that all guests approved. A concrete digest must
// match each guest's approval for the current board.
func (s *trioSession) guestsApproved(digest [sha256.Size]byte) bool {
	for _, approval := range s.approval[1:] {
		if approval == [sha256.Size]byte{} || digest != [sha256.Size]byte{} && approval != digest {
			return false
		}
	}
	return true
}

func (s *trioSession) receive(from uint32, b []byte) (err error) {
	if s.stopped || s.released {
		return errTrioPhase
	}
	defer func() {
		if err != nil {
			s.stopped = true
		}
	}()
	slot := slices.IndexFunc(s.seats[:], func(p player) bool { return p.id == from })
	if slot < 0 || slot == s.local || s.local != 0 && slot != 0 || len(b) < trioHeader ||
		!bytes.Equal(b[4:20], s.key[:]) {
		return errPacket
	}
	rev, kind, data := le.Uint32(b[20:24]), le.Uint32(b), b[trioHeader:]
	if rev == 0 {
		return errPacket
	}
	if s.local == 0 {
		if rev < s.revision && !s.sealed && (kind == trioReady || kind == trioPick) {
			// A concurrent edit won. Its newer board retires all approvals
			// and the stale pending request at every participant.
			return nil
		}
		if rev != s.revision {
			return errTrioPhase
		}
		return s.hostReceive(slot, kind, data)
	}
	if kind == trioBoard {
		if s.sealed || rev != s.revision+1 || len(data) != teamBytes*len(s.seats) {
			return errTrioPhase
		}
		next := slices.Clone(s.teams)
		changes := 0
		for i, p := range s.seats {
			record := data[i*teamBytes : (i+1)*teamBytes]
			var choice team
			if !bytes.Equal(record, make([]byte, teamBytes)) {
				choice, err = decodeTeam(record)
				if err != nil || choice.owner != p.id {
					return errTeam
				}
			}
			if next[i] != choice {
				if i == s.local && (!s.pending || choice != s.request) {
					return errTeam
				}
				changes++
				next[i] = choice
			}
		}
		canonical, e := trioRosterBytes(next)
		if changes != 1 || e != nil || !bytes.Equal(canonical, data) {
			return errPacket
		}
		s.reset(next)
		return nil
	}
	if rev != s.revision || len(data) != sha256.Size || s.pending || s.prepared == nil {
		return errTrioPhase
	}
	d := s.approval[s.local]
	if d == [sha256.Size]byte{} || !bytes.Equal(d[:], data) {
		return errSetupMismatch
	}
	if kind == trioCheck && !s.sealed {
		s.sealed = true
		if err := s.preflight(); err != nil {
			return err
		}
		return s.emit(0, trioAck, d[:])
	}
	if kind == trioRelease && s.sealed {
		s.released = true
		return nil
	}
	return errTrioPhase
}

// receive permanently stops this session on failure. The sealed state
// prevents a second attempt even if the same start packet is replayed.
func (s *trioSession) preflight() error {
	if s.cfg.TrioPreflight != nil {
		return s.cfg.TrioPreflight()
	}
	return nil
}

func (s *trioSession) hostReceive(slot int, kind uint32, data []byte) error {
	if s.sealed {
		d := s.approval[0]
		if kind != trioAck || s.checked[slot] || !bytes.Equal(data, d[:]) {
			return errTrioPhase
		}
		s.checked[slot] = true
		if allSeatsTrue(s.checked[1:]) {
			if err := s.preflight(); err != nil {
				return err
			}
			// One guaranteed DirectPlay broadcast to the full, acknowledged
			// session. Separate sends could release one guest before a later
			// send failed. The guest still receives the same signed-off bytes.
			if err := s.cfg.Send(0, s.message(trioRelease, d[:])); err != nil {
				return err
			}
			s.released = true
		}
		return nil
	}
	switch kind {
	case trioPick:
		if len(data) != teamBytes {
			return errPacket
		}
		var pick team
		if !bytes.Equal(data, make([]byte, teamBytes)) {
			decoded, err := decodeTeam(data)
			if err != nil || decoded.owner != s.seats[slot].id {
				return errTeam
			}
			canonical, err := decoded.message(teamAdded)
			if err != nil || !bytes.Equal(data, canonical) {
				return errTeam
			}
			pick = decoded
		}
		next := slices.Clone(s.teams)
		next[slot] = pick
		return s.change(next)
	case trioReady:
		if len(data) != sha256.Size || !s.complete() {
			return errTrioPhase
		}
		s.approval[slot] = [sha256.Size]byte(data)
		return nil
	}
	return errPacket
}

// The launcher takes each profile once. A lost participant while waiting
// for any acknowledgement prevents any further local handoff.
func (s *trioSession) take() *GroupRound {
	if !s.released || s.stopped {
		return nil
	}
	r := s.prepared
	s.prepared = nil
	return r
}
