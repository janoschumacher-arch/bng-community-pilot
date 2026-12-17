package pregame

import (
	"bytes"
	"crypto/sha256"
	"slices"
	"strings"
)

// The guest provides a one-use challenge. The host returns it with a
// fresh session key, random game seed and exact seat. Only a proof from
// that same DirectPlay sender reserves the seat. No secret or local path
// is transmitted. The lobby name alone is never a seat identifier.
const (
	trioHello uint32 = 0x424e3320 + iota
	trioInvite
	trioAccept
	trioWaiting
	trioList
	trioListAck
	trioOpen
	trioVote
)

func trioMember(b []byte) (player, error) {
	p, err := decodePlayer(b)
	if err != nil || !validTrioPlayer(p) {
		return player{}, errTrioRoster
	}
	normal, _ := p.message(playerAdded)
	if !bytes.Equal(b, normal) {
		return player{}, errPacket
	}
	return p, nil
}

func (s *Trio) sendHello() error {
	msg := payload(trioHello, s.nonce[:])
	var host [nameBytes]byte
	if err := writeText(host[:], s.cfg.Opponent); err != nil {
		return err
	}
	me, _ := s.local.message(playerAdded)
	msg = append(msg, host[:]...)
	msg = append(msg, s.preset[:]...)
	return s.cfg.Send(0, append(msg, me...))
}

func (s *Trio) hello(sender uint32, name string, b []byte) error {
	const end = 20 + nameBytes
	if len(b) != end+sha256.Size+playerBytes || [16]byte(b[4:20]) == [16]byte{} {
		return errPacket
	}
	expected := s.cfg.Opponent
	if s.cfg.Hosting {
		expected = s.cfg.Nickname
	}
	var alias [nameBytes]byte
	if writeText(alias[:], expected) != nil || !bytes.Equal(alias[:], b[20:end]) {
		return errTrioRoster
	}
	if !bytes.Equal(b[end:end+sha256.Size], s.preset[:]) {
		return errSetupMismatch
	}
	guest, err := trioMember(b[end+sha256.Size:])
	if err != nil || guest.id != sender || name != "" && guest.name != name ||
		strings.EqualFold(guest.name, expected) || strings.EqualFold(guest.name, s.cfg.Nickname) {
		return errTrioRoster
	}
	if !s.cfg.Hosting {
		// A late arrival cannot have seen the earlier broadcast. Where
		// available, check it against the host's list in either order.
		// The broadcast on its own never authorizes a seat.
		if len(s.observed) >= len(s.seats)-2 || sender == s.seats[0].id ||
			slices.ContainsFunc(s.observed, func(p player) bool {
				return p.id == sender || strings.EqualFold(p.name, guest.name)
			}) || s.core != nil && !slices.Contains(s.seats[1:], guest) {
			return errTrioRoster
		}
		s.observed = append(s.observed, guest)
		return nil
	}
	slot := 0
	for i, p := range s.seats {
		if p.id == sender || strings.EqualFold(p.name, guest.name) {
			return errTrioRoster
		}
		if p.id == 0 && slot == 0 {
			slot = i
		}
	}
	if slot == 0 {
		return errTrioRoster
	}
	s.seats[slot] = guest
	m := payload(trioInvite, s.key[:])
	m = append(m, b[4:20]...)
	m = append(m, byte(slot))
	m = le.AppendUint32(m, s.seed)
	m = append(m, s.preset[:]...)
	for _, p := range []player{s.local, guest} {
		entry, _ := p.message(playerAdded)
		m = append(m, entry...)
	}
	s.proof[slot] = sha256.Sum256(m)
	return s.cfg.Send(sender, m)
}

func (s *Trio) invite(sender uint32, name string, b []byte) error {
	const head = 41 + sha256.Size
	if len(b) != head+2*playerBytes || [16]byte(b[4:20]) == [16]byte{} ||
		!bytes.Equal(b[20:36], s.nonce[:]) || b[36] < 1 || int(b[36]) >= len(s.seats) || !bytes.Equal(b[41:head], s.preset[:]) {
		return errPacket
	}
	host, err := trioMember(b[head : head+playerBytes])
	if err != nil || host.id != sender || s.sawSender(sender) || host.name != s.cfg.Opponent || name != "" && host.name != name {
		return errTrioRoster
	}
	me, err := trioMember(b[head+playerBytes:])
	if err != nil || me != s.local {
		return errTrioRoster
	}
	s.key, s.seat, s.seed = [16]byte(b[4:20]), int(b[36]), le.Uint32(b[37:])
	s.seats[0], s.seats[s.seat] = host, me
	s.proof[s.seat] = sha256.Sum256(b)
	return s.reply(0, trioAccept, s.proof[s.seat])
}

func (s *Trio) sawSender(id uint32) bool {
	return slices.ContainsFunc(s.observed, func(p player) bool { return p.id == id })
}

func allSeatsTrue(values []bool) bool {
	return !slices.Contains(values, false)
}

func (s *Trio) reply(slot int, kind uint32, proof [sha256.Size]byte) error {
	return s.cfg.Send(s.seats[slot].id, append(payload(kind, s.key[:]), proof[:]...))
}

func (s *Trio) admit(from int, kind uint32, data []byte) error {
	switch {
	case s.cfg.Hosting && kind == trioAccept && !s.joined[from]:
		if !bytes.Equal(data, s.proof[from][:]) {
			return errTrioRoster
		}
		s.joined[from] = true
		if !allSeatsTrue(s.joined[1:]) {
			return s.reply(from, trioWaiting, s.proof[from])
		}
		return s.publishList()
	case !s.cfg.Hosting && kind == trioWaiting && !s.joined[s.seat] && bytes.Equal(data, s.proof[s.seat][:]):
		s.joined[s.seat] = true
		return nil
	case !s.cfg.Hosting && kind == trioList && s.core == nil:
		return s.checkList(data)
	case s.cfg.Hosting && kind == trioListAck && s.core != nil && !s.confirmed[from] && bytes.Equal(data, s.listHash[:]):
		s.confirmed[from] = true
		if !allSeatsTrue(s.confirmed[1:]) {
			return nil
		}
		for i := 1; i < len(s.seats); i++ {
			if err := s.reply(i, trioOpen, s.listHash); err != nil {
				return err
			}
		}
	case !s.cfg.Hosting && kind == trioOpen && s.core != nil && bytes.Equal(data, s.listHash[:]):
	default:
		return errTrioPhase
	}
	s.open, s.readyRev = true, 1
	return nil
}

func (s *Trio) publishList() error {
	if err := s.newCore(); err != nil {
		return err
	}
	m := le.AppendUint32(payload(trioList, s.key[:]), s.seed)
	for _, p := range s.seats {
		entry, _ := p.message(playerAdded)
		m = append(m, entry...)
	}
	s.listHash = sha256.Sum256(m)
	for i := 1; i < len(s.seats); i++ {
		if err := s.cfg.Send(s.seats[i].id, bytes.Clone(m)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Trio) checkList(data []byte) error {
	if len(data) != 4+len(s.seats)*playerBytes || le.Uint32(data) != s.seed {
		return errTrioRoster
	}
	list := make([]player, len(s.seats))
	for i, old := range s.seats {
		p, err := trioMember(data[4+i*playerBytes : 4+(i+1)*playerBytes])
		if err != nil || old.id != 0 && old != p {
			return errTrioRoster
		}
		list[i] = p
	}
	if _, err := groupController(s.cfg, list); err != nil {
		return err
	}
	for _, guest := range s.observed {
		if !slices.Contains(list[1:], guest) {
			return errTrioRoster
		}
	}
	s.seats = list
	if err := s.newCore(); err != nil {
		return err
	}
	s.listHash = sha256.Sum256(append(payload(trioList, s.key[:]), data...))
	s.joined[s.seat] = true
	return s.reply(0, trioListAck, s.listHash)
}

func (s *Trio) newCore() error {
	cfg := s.cfg
	cfg.Send = s.sendSetup
	cfg.Generate = func(t Terrain) ([]byte, error) {
		if !s.terrain.SamePreview(t) {
			return nil, errSetupMismatch
		}
		return s.cfg.Generate(t)
	}
	core, err := newTrioSession(cfg, s.seats, s.key, s.seed)
	if err != nil {
		return err
	}
	if core.local != s.seat || !slices.Equal(core.choices, s.choices) {
		return errTrioRoster
	}
	s.core = core
	return nil
}
