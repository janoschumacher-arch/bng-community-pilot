package clientapp

import (
	"slices"

	"bngpilot/pc-helper/internal/portal"
)

// The existing title preparation remains independent of the optional
// presence evidence. Only the portal can tell whether the window is open.
type presenceChoice struct {
	from      int64
	offeredBy string
	slotCount int
	ready     bool
}

func fixedPresenceDate(a *portal.LeagueAppointment) bool {
	if a.Mediation || a.AgreedNow || a.Series || a.Selected < a.When || a.Selected >= a.Deadline ||
		a.PresentFrom <= 0 || a.PresentFrom > a.Selected || a.NowRef != "" || a.OpenRef != "" ||
		a.ProposeRef != "" || len(a.AcceptRefs) != 0 {
		return false
	}
	if a.OfferedBy == "" {
		return len(a.Slots) == 0
	}
	return (a.OfferedBy == "self" || a.OfferedBy == "other") && len(a.Slots) == 2
}

func newPresenceChoice(t *portal.LeaguePersonalTitle, a *portal.LeagueAppointment) *scheduleChoice {
	if t.Phase != "assigned" || !t.Participant || t.CanApply || t.UnderReview || t.DefensePaused ||
		t.VacationUntil != 0 || t.Alternate || t.Qualifying || a.When <= 0 || !fixedPresenceDate(a) ||
		a.PresentAt != 0 || !portal.ValidTitleRef(a.PresentRef) || a.PresentRef == a.PrepareRef {
		return nil
	}
	s := newScheduleChoice(a, a.Selected)
	s.presence = &presenceChoice{from: a.PresentFrom, offeredBy: a.OfferedBy, slotCount: len(a.Slots), ready: a.Ready}
	return s
}

func (s *scheduleChoice) confirmedPresent(a *portal.LeagueAppointment) bool {
	// During the request the agreed time can arrive, but neither the
	// selected date nor a previously granted start may be withdrawn.
	p := s.presence
	return fixedPresenceDate(a) && a.PresentRef == "" && a.Selected == s.at && a.PresentFrom == p.from &&
		a.PresentAt >= max(s.when, p.from) && a.PresentAt < s.deadline &&
		(a.Ready || !p.ready && a.PresentAt < s.at) &&
		a.OfferedBy == p.offeredBy && slices.Equal(a.Slots, s.slots[:p.slotCount])
}
