package pregame

import "errors"

const (
	closeDoor uint32 = 15
	openDoor  uint32 = 16
)

func (s *Session) supportsDoor() bool {
	return !s.cfg.Ranked && !s.cfg.ManualRoper && !s.cfg.MultiTeam
}

func (s *Session) canSetDoor() bool {
	return s.supportsDoor() && s.currentGuest()
}

// A four-team game has no classic door command. It still needs a fresh
// local revision for every guest, including a returning guest with the
// same name and DirectPlay ID.
func (s *Session) tracksGuest() bool {
	return s.supportsDoor() || s.cfg.MultiTeam && s.cfg.GuestManagement && s.editable() && s.cfg.ConfirmSetup
}

func (s *Session) currentGuest() bool {
	return s.cfg.Hosting && s.tracksGuest() && s.stage == forming && s.guest.id != 0 &&
		s.doorRevision != 0 && s.doorRevision < ^uint32(0) && !s.WaitingForTeamReply()
}

// The revision belongs to the host's local view. Never reuse a click after
// a guest leaves, even when DirectPlay assigns the next player the same ID.
func (s *Session) advanceDoor(closed bool) {
	s.doorClosed = closed
	if s.doorRevision < ^uint32(0) {
		s.doorRevision++
	}
}

// SetDoor gates guest roster changes only. Both confirmed teams, readiness,
// and the original conditions for starting the game remain intact.
func (s *Session) SetDoor(revision uint32, closed bool) error {
	if !s.canSetDoor() || revision != s.doorRevision || closed == s.doorClosed {
		return errors.New("Die Teamwahl hat sich geändert. Prüfe die Aufstellung erneut.")
	}
	kind := openDoor
	if closed {
		kind = closeDoor
	} else if t := s.deferredChoice; t != nil {
		// Confirm on the same reliable channel before the open signal.
		// An old client sees only the familiar team confirmation.
		if t.owner != s.guest.id || s.edit.key != 0 {
			return s.fail(errRoster)
		}
		if err := s.addTeam(*t); err != nil {
			return s.fail(err)
		}
		s.deferredChoice = nil
	}
	if err := s.send(s.guest.id, packet(kind, 4)); err != nil {
		return s.fail(err)
	}
	s.advanceDoor(closed)
	return nil
}
