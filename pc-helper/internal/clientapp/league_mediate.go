package clientapp

import (
	"slices"

	"bngpilot/pc-helper/internal/portal"
)

type mediationChoice struct {
	offeredBy string
	slotCount int
}

// The portal supplies the applicable deadline and checks its own clock.
// An offer from the second participant is a counterproposal for both seats.
func newMediationChoice(a *portal.LeagueAppointment) *scheduleChoice {
	ref := a.MediateRef
	if a.Mediation || !portal.ValidTitleRef(ref) || ref == a.ProposeRef || ref == a.NowRef ||
		slices.Contains(a.AcceptRefs, ref) || a.PrepareRef != "" || a.OpenRef != "" ||
		a.PresentRef != "" || a.PresentFrom != 0 || a.PresentAt != 0 {
		return nil
	}
	if a.OfferedBy == "" {
		if len(a.Slots) != 0 {
			return nil
		}
	} else if (a.OfferedBy != "other" && a.OfferedBy != "self") || len(a.Slots) != 2 ||
		a.Slots[0] == a.Slots[1] || min(a.Slots[0], a.Slots[1]) <= a.When || max(a.Slots[0], a.Slots[1]) >= a.Deadline {
		return nil
	}
	switch {
	case a.First && a.OfferedBy == "other" || !a.First && a.OfferedBy == "self":
		if a.MediateFrom != a.When {
			return nil
		}
	case !a.First && a.OfferedBy == "":
		if a.MediateFrom != a.Offer {
			return nil
		}
	default:
		if a.MediateFrom < a.Offer || a.MediateFrom >= a.Deadline {
			return nil
		}
	}
	s := newScheduleChoice(a, 0)
	s.requestMediation = &mediationChoice{offeredBy: a.OfferedBy, slotCount: len(a.Slots)}
	return s
}

func (s *scheduleChoice) confirmedMediation(t *portal.LeaguePersonalTitle) bool {
	a, before := t.Appointment, s.requestMediation
	return openSchedule(t) && a.Mediation && a.MediateRef == "" && a.MediateFrom == 0 &&
		a.PresentRef == "" && a.PresentAt == 0 && a.PresentFrom == 0 && a.PrepareRef == "" &&
		a.OpenRef == "" && a.NowRef == "" && a.OfferedBy == before.offeredBy &&
		slices.Equal(a.Slots, s.slots[:before.slotCount])
}
