package pregame

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"slices"
)

// The guest only probes after seeing the exact DirectPlay marker on a free
// offer. The host never initiates an extension with a legacy guest. Packets
// are sent to a single known peer using ordered, reliable delivery.
const (
	editProbe uint32 = 0x424e4701 + iota
	editWelcome
	editAdd
	editRemove
	editDenied
	editAck
	editCheck
	editCheckAck
	editHeader = 20 // kind, connection key, roster revision, guest request number
)

var (
	errEdit     = errors.New("Die Teamwahl ist nicht mehr aktuell. Prüfe die Aufstellung erneut.")
	errDiverged = errors.New("Die Aufstellungen stimmen nicht überein. Eröffnet eine neue Partie.")
)

type change struct {
	kind uint32
	item team
}
type teamEditor struct {
	probe, key                  uint64
	rev, ack, request, guestRev uint32
	pending                     *change
}

func editorKey() (uint64, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, err
	}
	if le.Uint64(b[:]) == 0 {
		return 0, errEdit
	}
	return le.Uint64(b[:]), nil
}

func (s *Session) editable() bool {
	return s.cfg.TeamEdit && !s.cfg.Ranked && !s.cfg.ManualRoper
}

func (s *Session) canRelease() bool {
	return s.editable() && (s.cfg.Hosting || !s.doorClosed) && !s.awaitingHandshake() && s.stage == forming && s.edit.pending == nil && s.requested == nil && !s.consent.pending &&
		s.owned(s.cfg.ID) > 0 && (s.edit.key != 0 || (s.cfg.Hosting && s.cfg.MultiTeam && s.guest.id == 0))
}

// A view from a previous guest must not be able to remove a freshly chosen
// team of the same name. A free host also versions the local view when a
// legacy guest joins, without changing what is sent to that guest.
func (s *Session) TeamRevision() uint32 {
	if s.edit.key != 0 || s.editable() && s.cfg.Hosting {
		return s.edit.rev
	}
	return 0
}

func (s *Session) awaitingHandshake() bool {
	return s.edit.probe != 0 || s.cfg.Hosting && s.edit.key != 0 && s.edit.ack == 0
}

// WaitingForTeamReply covers the editor handshake and changes in flight,
// never time spent deciding which team to select.
func (s *Session) WaitingForTeamReply() bool {
	return s.stage == forming && (s.edit.probe != 0 || s.edit.pending != nil ||
		s.consent.dirty || s.consent.pending || s.cfg.Hosting && s.consent.ack != s.consent.rev ||
		s.cfg.Hosting && s.edit.key != 0 && s.edit.ack != s.edit.rev)
}

func editMessage(kind uint32, key uint64, rev, id uint32) []byte {
	b := packet(kind, editHeader)
	le.PutUint64(b[4:], key)
	le.PutUint32(b[12:], rev)
	le.PutUint32(b[16:], id)
	return b
}

func (s *Session) editProof(kind uint32) ([]byte, error) {
	if s.consent.rev != 0 && (kind == editCheck || kind == editCheckAck) {
		return s.consentProof(kind, s.consent.rev, s.consent.ready)
	}
	msg := editMessage(kind, s.edit.key, s.edit.rev, 0)
	h := sha256.New()
	for _, t := range s.teams {
		record, err := t.message(teamAdded)
		if err != nil {
			return nil, err
		}
		h.Write(record)
	}
	return h.Sum(msg), nil
}

func (s *Session) sendProof(to, kind uint32) error {
	b, err := s.editProof(kind)
	if err != nil {
		return err
	}
	return s.send(to, b)
}

func (s *Session) probeTeamEdit() error {
	if !s.editable() || s.edit.probe != 0 || s.edit.key != 0 {
		return nil
	}
	k, err := editorKey()
	if err != nil {
		return err
	}
	s.edit.probe = k
	return s.send(s.host.id, editMessage(editProbe, k, 0, 0))
}

func (s *Session) offerTeamEdit(packet []byte) error {
	if !s.editable() || s.stage != forming || s.edit.ack != 0 || s.deferredChoice != nil || s.owned(s.guest.id) != 0 {
		return nil
	}
	if len(packet) != editHeader || le.Uint64(packet[4:]) == 0 || le.Uint64(packet[12:]) != 0 {
		return errPacket
	}
	// A delayed probe may race a new guest that reused the old player ID.
	// Until our welcome is acknowledged, echo each challenge with the
	// same fresh host key and unchanged lineup.
	if s.edit.key == 0 {
		key, err := editorKey()
		if err != nil {
			return err
		}
		s.edit = teamEditor{key: key, rev: s.edit.rev + 1}
	}
	welcome, err := s.editProof(editWelcome)
	if err != nil {
		return err
	}
	return s.send(s.guest.id, append(welcome, packet[4:12]...))
}

func (s *Session) acceptTeamEdit(packet []byte) error {
	if s.edit.probe == 0 || s.edit.key != 0 || s.stage != forming {
		return nil
	}
	if len(packet) != editHeader+sha256.Size+8 {
		return errPacket
	}
	if le.Uint64(packet[len(packet)-8:]) != s.edit.probe {
		return nil
	}
	key, rev := le.Uint64(packet[4:]), le.Uint32(packet[12:])
	if key == 0 || rev == 0 {
		return errPacket
	}
	s.edit = teamEditor{key: key, rev: rev}
	welcome, err := s.editProof(editWelcome)
	if err != nil {
		return err
	}
	if !bytes.Equal(packet[:len(welcome)], welcome) {
		return errDiverged
	}
	if err := s.probeConsent(); err != nil {
		return err
	}
	return s.sendProof(s.host.id, editAck)
}

// ReleaseTeam removes exactly one confirmed local entry. It never changes
// the other player's choices or the underlying saved teams.
func (s *Session) ReleaseTeam(name string) error {
	if !s.canRelease() {
		return errEdit
	}
	for _, t := range s.teams {
		if t.owner == s.cfg.ID && t.name == name {
			return s.editLocal(change{editRemove, t})
		}
	}
	return errEdit
}

func (s *Session) allowedChange(c change) bool {
	if c.kind == editRemove {
		return slices.Contains(s.teams, c.item)
	}
	return c.kind == editAdd && s.owned(c.item.owner) < s.perPlayer() && (!s.cfg.MultiTeam || s.teamNamed(c.item.name) == nil)
}

func (s *Session) editLocal(c change) error {
	if !s.allowedChange(c) {
		return errEdit
	}
	s.notice = ""
	if s.cfg.Hosting {
		if err := s.publishChange(c, 0); err != nil {
			return s.fail(err)
		}
		return nil
	}
	if s.edit.key == 0 || s.edit.pending != nil {
		return errEdit
	}
	s.edit.request++
	s.edit.pending = &c
	if err := s.sendChange(s.host.id, c, s.edit.request); err != nil {
		return s.fail(err)
	}
	return nil
}

func (s *Session) sendChange(to uint32, c change, id uint32) error {
	record, err := c.item.message(c.kind)
	if err != nil {
		return err
	}
	msg := editMessage(c.kind, s.edit.key, s.edit.rev, id)
	return s.send(to, append(msg, record[4:]...))
}

func (s *Session) decodeChange(kind uint32, b []byte) (change, error) {
	if len(b) != editHeader+teamBytes-4 {
		return change{}, errPacket
	}
	t, err := s.incomingTeam(payload(kind, b[editHeader:]))
	return change{kind, t}, err
}

func (s *Session) applyChange(c change) {
	if c.kind == editRemove {
		i := slices.Index(s.teams, c.item)
		s.teams = slices.Delete(s.teams, i, i+1)
	} else {
		s.teams = append(s.teams, c.item)
	}
	s.slots[5] = 12
	if s.owned(s.guest.id) > 0 && s.guest.id != 0 {
		s.slots[5] = 11
	}
	s.edit.rev++
	s.notice = ""
}

func (s *Session) publishChange(c change, id uint32) error {
	s.applyChange(c)
	if s.guest.id == 0 {
		return nil
	}
	if id != 0 {
		s.edit.guestRev = s.edit.rev
	}
	if err := s.sendChange(s.guest.id, c, id); err != nil {
		return err
	}
	return s.setupChanged()
}

// Only the host serializes changes. Requests can cross a host edit. Two
// unrelated changes may both succeed, but a guest cannot replay an old
// operation against a new selection.
func (s *Session) editFromGuest(kind uint32, data []byte) error {
	if kind == editProbe {
		return s.offerTeamEdit(data)
	}
	if s.edit.key == 0 {
		return nil
	}
	if len(data) < editHeader {
		return errPacket
	}
	if le.Uint64(data[4:]) != s.edit.key {
		return nil
	}
	rev, id := le.Uint32(data[12:]), le.Uint32(data[16:])
	switch kind {
	case editAdd, editRemove:
		if id <= s.edit.request {
			return nil
		}
		if id != s.edit.request+1 || rev == 0 || rev > s.edit.rev || rev < s.edit.guestRev {
			return errEdit
		}
		c, err := s.decodeChange(kind, data)
		if err != nil {
			return err
		}
		if c.item.owner != s.guest.id || s.awaitingHandshake() {
			return errRoster
		}
		if s.stage == checking && kind == editRemove {
			if !s.allowedChange(c) {
				return errDiverged
			}
			// A guest withdrew before it received our start request. It will
			// withhold its start ACK. Stay in this same preparation.
			s.stage = forming
		}
		if s.stage != forming {
			return errEdit
		}
		s.edit.request = id
		if s.doorClosed || !s.allowedChange(c) {
			return s.send(s.guest.id, editMessage(editDenied, s.edit.key, s.edit.rev, id))
		}
		return s.publishChange(c, id)
	case editAck, editCheckAck:
		if rev < s.edit.rev || kind == editCheckAck && id < s.consent.rev {
			return nil
		}
		expected, err := s.editProof(kind)
		if err != nil {
			return err
		}
		if !bytes.Equal(expected, data) {
			return errDiverged
		}
		if kind == editAck {
			s.edit.ack = rev
		} else if s.stage == checking {
			return s.afterStartAck()
		}
		return nil
	}
	return errPacket
}

func (s *Session) editFromHost(kind uint32, data []byte) error {
	if kind == editWelcome {
		return s.acceptTeamEdit(data)
	}
	if s.edit.key == 0 {
		return nil
	}
	if len(data) < editHeader {
		return errPacket
	}
	if le.Uint64(data[4:]) != s.edit.key {
		return nil
	}
	rev, id := le.Uint32(data[12:]), le.Uint32(data[16:])
	switch kind {
	case editAdd, editRemove:
		if rev <= s.edit.rev {
			return nil
		}
		if s.stage != forming || rev != s.edit.rev+1 {
			return errDiverged
		}
		c, err := s.decodeChange(kind, data)
		if err != nil {
			return err
		}
		if c.item.owner == s.cfg.ID {
			if id == 0 || s.edit.pending == nil || id != s.edit.request || *s.edit.pending != c {
				return errDiverged
			}
			s.edit.pending = nil
		} else if c.item.owner != s.host.id || id != 0 {
			return errRoster
		}
		if !s.allowedChange(c) {
			return errDiverged
		}
		s.applyChange(c)
		if err := s.setupChanged(); err != nil {
			return err
		}
		return s.sendProof(s.host.id, editAck)
	case editDenied:
		if s.edit.pending == nil || id != s.edit.request {
			return nil
		}
		if len(data) != editHeader || rev != s.edit.rev || s.stage != forming {
			return errDiverged
		}
		s.edit.pending = nil
		s.notice = "Die Auswahl hat sich geändert. Prüfe die freien Teams."
		return nil
	case editCheck:
		if s.stage != forming || rev < s.edit.rev || id < s.consent.rev {
			return nil
		}
		expected, err := s.editProof(kind)
		if err != nil {
			return err
		}
		if !bytes.Equal(expected, data) {
			return errDiverged
		}
		if s.edit.pending != nil || s.consent.pending {
			return nil
		}
		if !s.complete() || !s.guestAgrees() {
			return errRoster
		}
		if err := s.validateRules(); err != nil {
			return err
		}
		s.stage = checking
		return s.sendProof(s.host.id, editCheckAck)
	}
	return errPacket
}
