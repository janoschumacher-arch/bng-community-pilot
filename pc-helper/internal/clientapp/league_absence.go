package clientapp

import (
	"slices"

	"bngpilot/pc-helper/internal/portal"
)

type absenceChoice struct {
	from      int64
	offeredBy string
	slotCount int
}

// A waiting period can be shown on older portals. Only an explicit offer
// for a scheduled date can authorize a report, never the desktop clock.
func absenceDate(a *portal.LeagueAppointment) bool {
	if a.When <= 0 || a.Selected < a.When || a.AbsenceFrom < a.Selected || a.AbsenceFrom >= a.Deadline ||
		a.Series || a.Mediation || a.AgreedNow || a.NowRef != "" || a.OpenRef != "" ||
		a.ProposeRef != "" || len(a.AcceptRefs) != 0 || a.MediateRef != "" || a.MediateFrom != 0 {
		return false
	}
	if a.OfferedBy == "" {
		return len(a.Slots) == 0
	}
	return (a.OfferedBy == "self" || a.OfferedBy == "other") && len(a.Slots) == 2 &&
		a.Slots[0] != a.Slots[1] && min(a.Slots[0], a.Slots[1]) > a.When && max(a.Slots[0], a.Slots[1]) < a.Deadline
}

func reviewedAbsence(a *portal.LeagueAppointment) bool {
	return a.AbsenceReported && !a.Ready && a.StatementUntil > a.AbsenceFrom && a.StatementUntil <= 8640000000000000 &&
		a.AbsenceRef == "" && a.PrepareRef == "" && a.PresentRef == ""
}

func absenceStatus(t *portal.LeaguePersonalTitle, src, view *portal.LeagueAppointment) *scheduleChoice {
	if t.Phase != "assigned" || !t.Participant || t.CanApply || t.DefensePaused || t.VacationUntil != 0 ||
		t.Alternate || t.Qualifying || !absenceDate(src) {
		return nil
	}
	if t.UnderReview {
		if reviewedAbsence(src) {
			view.AbsenceFrom, view.AbsenceReported, view.StatementUntil = src.AbsenceFrom, true, src.StatementUntil
		}
		return nil
	}
	if src.AbsenceReported || src.StatementUntil != 0 {
		return nil
	}
	view.AbsenceFrom = src.AbsenceFrom
	ref := src.AbsenceRef
	if !src.Ready || !fixedPresenceDate(src) || !portal.ValidTitleRef(ref) ||
		ref == src.PresentRef || ref == src.PrepareRef || src.Selected-src.PresentFrom != src.AbsenceFrom-src.Selected {
		return nil
	}
	s := newScheduleChoice(src, src.Selected)
	s.absence = &absenceChoice{from: src.AbsenceFrom, offeredBy: src.OfferedBy, slotCount: len(src.Slots)}
	return s
}

func (s *scheduleChoice) confirmedAbsence(a *portal.LeagueAppointment) bool {
	before := s.absence
	return absenceDate(a) && reviewedAbsence(a) && a.Selected == s.at && a.AbsenceFrom == before.from &&
		a.OfferedBy == before.offeredBy && slices.Equal(a.Slots, s.slots[:before.slotCount])
}
