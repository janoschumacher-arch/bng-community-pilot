package pregame

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"slices"
)

// Only the guest probes, after verifying the TeamEdit welcome and before
// its first editAck on the same ordered link. 0.2.7 ignores this range and
// completes TeamEdit normally. Older menus never receive the probe.
const (
	consentProbe uint32 = 0x424e4711 + iota
	consentOffer
	consentChange
	consentRequest
	consentAck
	chatRequest
	chatLine
	consentBytes = editHeader + 1 + sha256.Size
)

var (
	errConsent       = errors.New("Die Spielvorbereitung hat sich geändert. Prüfe Teams, Karte und Regeln erneut.")
	errSetupMismatch = errors.New("Die Angaben zu Teams, Karte oder Regeln stimmen nicht überein.")
)

type setupConsent struct {
	canDismiss                    bool
	probed, ready, pending, dirty bool
	generation, rev, ack          uint32
	chat                          setupChat
}

func (s *Session) setupEnabled() bool {
	return s.editable() && s.cfg.ConfirmSetup && s.edit.key != 0
}

func (s *Session) guestAgrees() bool {
	c := &s.consent
	return c.rev == 0 || c.ready && !c.pending && !c.dirty && (!s.cfg.Hosting || c.ack == c.rev)
}

func (s *Session) canReady() bool {
	c := &s.consent
	return c.rev != 0 && !s.cfg.Hosting && s.stage == forming && !c.dirty && !c.pending && s.complete()
}

func (s *Session) consentView(v *Snapshot) {
	c := &s.consent
	if c.rev == 0 {
		return
	}
	v.ConfirmSetup = true
	v.SetupGeneration = c.generation
	v.ReadyRevision = c.rev
	v.GuestReady = c.ready && !c.pending && s.edit.pending == nil
	v.CanReady = s.canReady()
	v.CanTalk = s.canTalk()
	v.SetupChat = slices.Clone(c.chat.lines)
}

func (s *Session) probeConsent() error {
	if !s.setupEnabled() {
		return nil
	}
	s.consent.probed = true
	return s.send(s.host.id, editMessage(consentProbe, s.edit.key, s.edit.rev, 0))
}

// The revision in the final DWORD is independent from the lineup revision.
// Hash the shared wire records, never local file names, addresses, labels
// or asynchronously produced preview images. Both peers recompute the proof.
func (s *Session) consentProof(kind, rev uint32, ready bool) ([]byte, error) {
	msg := append(editMessage(kind, s.edit.key, s.edit.rev, rev), 0)
	if ready {
		msg[editHeader] = 1
	}
	h := sha256.New()
	h.Write(msg)
	h.Write([]byte{byte(s.perPlayer()), byte(len(s.teams))})
	h.Write(s.game)
	for _, p := range []player{s.host, s.guest} {
		record, err := p.message(playerAdded)
		if err != nil {
			return nil, err
		}
		h.Write(record[:26])
	}
	for _, t := range s.teams {
		record, err := t.message(teamAdded)
		if err != nil {
			return nil, err
		}
		h.Write(record)
	}
	for _, b := range s.settingsPackets() {
		h.Write(le.AppendUint32(nil, uint32(len(b))))
		h.Write(b)
	}
	return h.Sum(msg), nil
}

func (s *Session) sendConsent(to, kind uint32, ready bool) error {
	b, err := s.consentProof(kind, s.consent.rev, ready)
	if err != nil {
		return err
	}
	return s.send(to, b)
}

// Only the host allocates revisions. The counter outlives a departing guest
// so an old UI command cannot address a new guest even with the same name.
func (s *Session) publishConsent(kind uint32, ready bool) error {
	if s.lastConsent == ^uint32(0) {
		return errConsent
	}
	s.lastConsent++
	if kind == consentOffer {
		// The first public revision identifies this chat even if the UI
		// missed a same-name guest leaving and returning. Never expose the key.
		s.consent.generation = s.lastConsent
	}
	s.consent.rev, s.consent.ready = s.lastConsent, ready
	return s.sendConsent(s.guest.id, kind, ready)
}

func (s *Session) setupChanged() error {
	if s.consent.rev == 0 {
		return nil
	}
	if s.cfg.Hosting {
		return s.publishConsent(consentChange, false)
	}
	// No click may approve a mixture of old and new settings while the
	// complete host snapshot and its corresponding proof are in flight.
	s.consent.dirty, s.consent.ready = true, false
	return nil
}

// SetReady lets the guest grant or revoke consent for exactly this view.
// The host commits it and the guest acknowledges the resulting revision.
func (s *Session) SetReady(revision uint32, ready bool) error {
	if !s.canReady() || revision != s.consent.rev || ready == s.consent.ready {
		return errConsent
	}
	if err := s.validateRules(); err != nil {
		return err
	}
	s.consent.pending = true
	if err := s.sendConsent(s.host.id, consentRequest, ready); err != nil {
		return s.fail(err)
	}
	return nil
}

func (s *Session) receiveConsent(kind uint32, b []byte) error {
	if !s.setupEnabled() {
		return nil
	}
	c := &s.consent
	if c.rev == 0 && !(s.cfg.Hosting && kind == consentProbe && s.edit.ack == 0 ||
		!s.cfg.Hosting && kind == consentOffer && c.probed) {
		return nil
	}
	if len(b) < editHeader {
		return errPacket
	}
	if le.Uint64(b[4:]) != s.edit.key {
		return nil
	}
	if kind == consentProbe {
		if !s.cfg.Hosting || s.stage != forming || c.rev != 0 || s.edit.ack != 0 {
			return nil
		}
		if !bytes.Equal(b, editMessage(consentProbe, s.edit.key, s.edit.rev, 0)) {
			return errPacket
		}
		return s.publishConsent(consentOffer, false)
	}
	if kind == chatRequest || kind == chatLine {
		return s.receiveChat(kind, b)
	}
	if len(b) != consentBytes || b[editHeader] > 1 {
		return errPacket
	}
	rev, ready := le.Uint32(b[16:]), b[editHeader] == 1
	if rev == 0 {
		return errPacket
	}
	if rev < c.rev || rev == c.rev && (kind == consentChange || kind == consentOffer) {
		return nil
	}
	expected, err := s.consentProof(kind, rev, ready)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, b) {
		return errSetupMismatch
	}
	if s.cfg.Hosting {
		if rev != c.rev {
			return errConsent
		}
		switch kind {
		case consentAck:
			if ready != c.ready {
				return errSetupMismatch
			}
			c.ack = rev
			return nil
		case consentRequest:
			if ready == c.ready || c.ack != rev || !s.complete() {
				return errConsent
			}
			// The guest can retract before receiving our start check. It
			// withholds editCheckAck, so no terrain has been generated yet.
			if !ready && s.stage == checking {
				s.stage = forming
			}
			if s.stage != forming {
				return errConsent
			}
			return s.publishConsent(consentChange, ready)
		}
		return errPacket
	}
	if s.stage != forming {
		return errConsent
	}
	switch kind {
	case consentOffer:
		if c.rev != 0 || !c.probed || ready {
			return errConsent
		}
		c.generation = rev
	case consentChange:
		// Without a settings/lineup change only our own outstanding
		// request may change the decision. A host cannot approve itself.
		if rev != c.rev+1 || c.dirty && ready || !c.dirty && (!c.pending || ready == c.ready) {
			return errConsent
		}
	default:
		return errPacket
	}
	c.probed, c.pending, c.dirty = false, false, false
	c.rev, c.ready = rev, ready
	if err := s.sendConsent(s.host.id, consentAck, ready); err != nil {
		return err
	}
	if kind == consentOffer {
		return s.announceDismissal()
	}
	return nil
}
