package pregame

import (
	"bytes"
	"errors"
	"slices"
)

const (
	teamRemoved    = 11
	guestDismissed = 19
)

var errDismissed = errors.New("Der Gastgeber hat dich aus der Spielvorbereitung entfernt.")

// A classic host sends kind 11 for a single roster entry. Selecting the
// computer in the tree may additionally produce kind 2. The DirectPlay
// participant stays connected in either case, and may request another team.
// Kind 19, by contrast, is addressed directly to the departing guest.
func (s *Session) classicRemoval(kind uint32, data []byte) error {
	if !s.supportsDoor() || s.edit.key != 0 || s.edit.probe != 0 || s.guest.id != s.cfg.ID {
		return nil
	}
	if kind == guestDismissed {
		// The second DWORD remains constant across different guest IDs and
		// is not an identity. Never route a message based on its contents.
		if len(data) != 8 {
			return errPacket
		}
		return errDismissed
	}
	if len(data) != 28 {
		return errPacket
	}
	owner := le.Uint32(data[4:8])
	name := data[8 : 8+nameBytes]
	if bytes.IndexByte(name, 0) <= 0 {
		return errPacket
	}
	old := s.team(owner)
	if old == nil || old.name != text(name) {
		return nil
	}
	if s.stage != forming {
		return errRoster
	}
	s.teams = slices.DeleteFunc(s.teams, func(t team) bool { return t.owner == owner })
	if owner == s.cfg.ID {
		s.slots[5] = 12
		s.notice = "Der Gastgeber hat dein Team zurückgenommen. Wähle erneut."
	}
	return nil
}
