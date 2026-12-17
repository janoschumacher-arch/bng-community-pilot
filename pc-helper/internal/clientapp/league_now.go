package clientapp

import (
	"slices"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

// The pilot prunes old promises on receipt of a new one, not on a GET.
// Never infer the server's current time from the PC clock.
const nowWindow = int64(15 * time.Minute / time.Millisecond)

type nowChoice struct {
	own, other int64
	offeredBy  string
	slotCount  int
}

func validNowAgreement(a *portal.LeagueAppointment) bool {
	first, last := min(a.OwnNow, a.OtherNow), max(a.OwnNow, a.OtherNow)
	return a.AgreedNow && !a.Mediation && a.When > 0 && first >= a.When && last < a.Deadline &&
		last-first < nowWindow && a.Selected == last
}

// A stale single promise can still be shown. Renewing requires a new click.
func validNowOffer(a *portal.LeagueAppointment) bool {
	if a.Mediation || a.AgreedNow || a.PrepareRef != "" || a.OpenRef != "" ||
		!portal.ValidTitleRef(a.NowRef) || a.NowRef == a.ProposeRef || slices.Contains(a.AcceptRefs, a.NowRef) ||
		a.OwnNow != 0 && a.OtherNow != 0 ||
		a.OwnNow != 0 && (a.OwnNow < a.When || a.OwnNow >= a.Deadline) ||
		a.OtherNow != 0 && (a.OtherNow < a.When || a.OtherNow >= a.Deadline) {
		return false
	}
	if a.OfferedBy == "" {
		return len(a.Slots) == 0
	}
	return (a.OfferedBy == "self" || a.OfferedBy == "other") && len(a.Slots) == 2
}

func newNowChoice(a *portal.LeagueAppointment) *scheduleChoice {
	s := newScheduleChoice(a, 0)
	s.immediate = &nowChoice{own: a.OwnNow, other: a.OtherNow, offeredBy: a.OfferedBy, slotCount: len(a.Slots)}
	return s
}

func (s *scheduleChoice) confirmedNow(t *portal.LeaguePersonalTitle) bool {
	a, prior := t.Appointment, s.immediate
	if a.Mediation || a.OpenRef != "" || a.OfferedBy != prior.offeredBy || !slices.Equal(a.Slots, s.slots[:prior.slotCount]) ||
		a.OwnNow < a.When || a.OwnNow >= a.Deadline {
		return false
	}
	first := a.OwnNow
	if a.AgreedNow {
		if !validNowAgreement(a) || !a.Ready || !portal.ValidTitleRef(a.PrepareRef) ||
			a.NowRef != "" || a.ProposeRef != "" || len(a.AcceptRefs) != 0 {
			return false
		}
		first = min(a.OwnNow, a.OtherNow)
	} else if !openSchedule(t) || a.OtherNow != 0 || !validNowOffer(a) {
		return false
	}
	// A previous timestamp can only disappear after its entire window.
	continues := func(old, current int64) bool {
		return old == 0 || old == current && old == first || first-old >= nowWindow
	}
	return continues(prior.own, a.OwnNow) && continues(prior.other, a.OtherNow)
}

func (s *scheduleChoice) nowMessage(a *portal.LeagueAppointment) string {
	if a.AgreedNow {
		return "Beide haben zugesagt. Ihr könnt die Titelpartie vorbereiten."
	}
	if a.OwnNow == s.immediate.own {
		return "Deine Sofortzusage wurde nicht verlängert."
	}
	return "Sofortzusage gespeichert."
}
