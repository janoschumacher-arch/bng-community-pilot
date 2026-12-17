package pregame

import (
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const chatLimit = 40

var errSetupChat = errors.New("Die Nachricht kann in dieser Spielvorbereitung nicht gesendet werden.")

// The host assigns line numbers to give both sides the same order even
// for simultaneous messages. Only a digest is retained for pending echoes.
type setupChat struct {
	last, guestSeq uint32
	lines          []SetupMessage
	pending        [][sha256.Size]byte
}

func (s *Session) canTalk() bool {
	c := &s.consent
	return s.stage == forming && c.rev != 0 && !c.dirty && !c.pending && (!s.cfg.Hosting || c.ack != 0) &&
		s.host.id != 0 && s.guest.id != 0 && len(c.chat.pending) < chatLimit
}

func validSetupText(text string) bool {
	if len(text) > 180*utf8.UTFMax || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 180 || strings.TrimSpace(text) == "" {
		return false
	}
	for _, r := range text {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return false
		}
	}
	return true
}

// SendChat never sends via the lobby. A chat belongs to one negotiated
// DirectPlay link, and survives changes to the shared setup on that link.
func (s *Session) SendChat(revision uint32, text string) error {
	if !s.canTalk() || revision != s.consent.rev {
		return errSetupChat
	}
	if !validSetupText(text) {
		return errors.New("Schreibe eine Nachricht mit höchstens 180 Zeichen ohne Steuerzeichen.")
	}
	c := &s.consent.chat
	if s.cfg.Hosting {
		if err := s.publishChat(0, text); err != nil {
			return s.fail(err)
		}
		return nil
	}
	seq := c.guestSeq + uint32(len(c.pending)) + 1
	if seq == 0 {
		return errSetupChat
	}
	msg := editMessage(chatRequest, s.edit.key, seq, 0)
	if err := s.send(s.host.id, append(msg, text...)); err != nil {
		return s.fail(err)
	}
	c.pending = append(c.pending, sha256.Sum256([]byte(text)))
	return nil
}

func (s *Session) appendChat(ref uint32, text string) {
	c := &s.consent.chat
	sender := s.host.name
	if ref != 0 {
		sender = s.guest.name
		c.guestSeq = ref
	}
	c.last++
	if len(c.lines) == chatLimit {
		c.lines = slices.Delete(c.lines, 0, 1)
	}
	c.lines = append(c.lines, SetupMessage{ID: c.last, Sender: sender, Text: text})
}

func (s *Session) publishChat(ref uint32, text string) error {
	next := s.consent.chat.last + 1
	if next == 0 {
		return errSetupChat
	}
	msg := editMessage(chatLine, s.edit.key, next, ref)
	if err := s.send(s.guest.id, append(msg, text...)); err != nil {
		return err
	}
	s.appendChat(ref, text)
	return nil
}

// The caller has already matched the sender ID and the current editor key.
func (s *Session) receiveChat(kind uint32, b []byte) error {
	// A legitimate line can cross a start that the guest retracts. Consume
	// that sequence number even though neither UI can send during checking.
	if s.stage != forming && s.stage != checking {
		return nil
	}
	c := &s.consent.chat
	seq, ref := le.Uint32(b[12:]), le.Uint32(b[16:])
	text := string(b[editHeader:])
	if seq == 0 || !validSetupText(text) {
		return errPacket
	}
	if s.cfg.Hosting {
		// The first state acknowledgement may already be superseded by
		// a host rule change. This chat belongs to the same negotiated peer.
		if kind != chatRequest || ref != 0 {
			return errPacket
		}
		if seq <= c.guestSeq {
			return nil
		}
		if seq != c.guestSeq+1 {
			return errPacket
		}
		return s.publishChat(seq, text)
	}
	if kind != chatLine {
		return errPacket
	}
	if seq <= c.last {
		return nil
	}
	if seq != c.last+1 {
		return errPacket
	}
	if ref != 0 {
		if ref != c.guestSeq+1 || len(c.pending) == 0 || c.pending[0] != sha256.Sum256(b[editHeader:]) {
			return errPacket
		}
		c.pending = slices.Delete(c.pending, 0, 1)
	}
	s.appendChat(ref, text)
	return nil
}
