package pregame

import "bytes"

// New guests advertise this operation once, after negotiating setup
// consent. Older hosts ignore the extra kind. A host never probes a
// classic guest or assumes support solely from the TeamEdit marker.
const (
	dismissSupported uint32 = 0x424e4721
	dismissRequest   uint32 = 0x424e4722
)

func (s *Session) announceDismissal() error {
	if !s.cfg.GuestManagement || !s.tracksGuest() {
		return nil
	}
	return s.send(s.host.id, editMessage(dismissSupported, s.edit.key, s.consent.generation, s.cfg.ID))
}

func (s *Session) receiveDismissal(sender, kind uint32, data []byte) error {
	if !s.cfg.GuestManagement || !s.tracksGuest() || s.stage != forming || s.edit.key == 0 || s.consent.generation == 0 {
		return nil
	}
	if s.cfg.Hosting {
		if sender == s.guest.id && kind == dismissSupported && bytes.Equal(data, editMessage(kind, s.edit.key, s.consent.generation, s.guest.id)) {
			s.consent.canDismiss = true
		}
		return nil
	}
	if kind == dismissRequest && sender == s.host.id && bytes.Equal(data, editMessage(kind, s.edit.key, s.consent.rev, s.cfg.ID)) {
		return errDismissed
	}
	return nil
}

func (s *Session) canDismissGuest() bool {
	if !s.cfg.GuestManagement || !s.currentGuest() {
		return false
	}
	if s.edit.key != 0 {
		return s.consent.canDismiss && s.consent.generation != 0 && s.consent.rev != 0
	}
	// Before a guest's first ordinary team request, a delayed extension
	// handshake could still identify a different protocol.
	return !s.cfg.MultiTeam && s.owned(s.guest.id) == 1
}

// DismissGuest asks exactly the currently selected guest to leave. A
// successful send does not release the seat. Only the corresponding
// DirectPlay destroy event can return this session to forming.
func (s *Session) DismissGuest(name string, door, ready uint32) error {
	if !s.canDismissGuest() || s.guest.name != name || door != s.doorRevision || ready != s.consent.rev {
		return errEdit
	}
	msg := signal(guestDismissed, 0)
	if s.edit.key != 0 {
		msg = editMessage(dismissRequest, s.edit.key, s.consent.rev, s.guest.id)
	}
	if err := s.send(s.guest.id, msg); err != nil {
		return s.fail(err)
	}
	s.stage = dismissing
	return nil
}
