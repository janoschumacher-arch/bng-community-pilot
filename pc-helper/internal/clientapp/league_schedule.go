package clientapp

import (
	"context"

	"bngpilot/pc-helper/internal/portal"
)

type leagueScheduleWriter interface {
	LeagueSchedule(ctx context.Context, token, account, mode, action, ref, slot1, slot2 string) (*portal.LeaguePersonal, error)
}

func scheduleAction(action string) string {
	switch action {
	case "league-propose":
		return "propose"
	case "league-accept":
		return "accept"
	case "league-now":
		return "now"
	case "league-present":
		return "present"
	case "league-absence":
		return "absence"
	case "league-mediate":
		return "mediate"
	}
	return ""
}

// Keep only the immutable facts needed for confirmation. The browser
// cannot choose an appointment ID or supply its own acceptance timestamp.
type scheduleChoice struct {
	when, offer, answer, deadline, at int64
	first, qualifier, mediation       bool
	slots                             [2]int64
	immediate                         *nowChoice
	presence                          *presenceChoice
	absence                           *absenceChoice
	requestMediation                  *mediationChoice
}

func newScheduleChoice(a *portal.LeagueAppointment, at int64) *scheduleChoice {
	s := &scheduleChoice{when: a.When, offer: a.Offer, answer: a.Answer, deadline: a.Deadline,
		first: a.First, qualifier: a.Qualifier, mediation: a.Mediation, at: at}
	copy(s.slots[:], a.Slots)
	return s
}

func openSchedule(t *portal.LeaguePersonalTitle) bool {
	a := t.Appointment
	return t.Phase == "assigned" && t.Participant && !t.UnderReview && !t.Alternate && !t.Qualifying &&
		!t.CanApply && !t.DefensePaused && t.VacationUntil == 0 && a != nil && !a.Series && !a.Ready && a.Selected == 0 && a.When > 0 &&
		!a.AgreedNow && a.When < a.Offer && a.Offer < a.Answer && a.Answer < a.Deadline
}

func (s *scheduleChoice) matchesRequest(action string, first, second int64) bool {
	if s == nil {
		return false
	}
	if s.absence != nil || action == "absence" {
		return action == "absence" && s.absence != nil && first == 0 && second == 0
	}
	if s.requestMediation != nil || action == "mediate" {
		return action == "mediate" && s.requestMediation != nil && !s.mediation &&
			s.at == 0 && first == 0 && second == 0
	}
	if s.presence != nil || action == "present" {
		return action == "present" && s.presence != nil && first == 0 && second == 0
	}
	if s.immediate != nil || action == "now" {
		return action == "now" && s.immediate != nil && !s.mediation && s.at == 0 && first == 0 && second == 0
	}
	if action == "accept" {
		return s.at > s.when && s.at < s.deadline && first == 0 && second == 0
	}
	return action == "propose" && s.at == 0 && first > s.answer && second > s.answer &&
		first < s.deadline && second < s.deadline && first != second
}

func (s *scheduleChoice) confirmed(t *portal.LeaguePersonalTitle, first, second int64) bool {
	a := t.Appointment
	if a == nil || t.Phase != "assigned" || !t.Participant || t.UnderReview != (s.absence != nil) || t.Alternate || t.Qualifying ||
		t.CanApply || a.When != s.when || a.First != s.first || a.Qualifier != s.qualifier || a.Deadline != s.deadline ||
		t.DefensePaused || t.VacationUntil != 0 || a.Offer != s.offer || a.Answer != s.answer ||
		a.Series {
		return false
	}
	if s.absence != nil {
		return s.confirmedAbsence(a)
	}
	if s.requestMediation != nil {
		return s.confirmedMediation(t)
	}
	if s.immediate != nil {
		return s.confirmedNow(t)
	}
	if s.presence != nil {
		return s.confirmedPresent(a)
	}
	if a.AgreedNow || a.ProposeRef != "" || len(a.AcceptRefs) != 0 {
		return false
	}
	if s.at != 0 {
		return a.Selected == s.at && !a.Mediation && a.OfferedBy == "other" && len(a.Slots) == 2 &&
			a.Slots[0] == s.slots[0] && a.Slots[1] == s.slots[1]
	}
	return openSchedule(t) && a.Mediation == s.mediation && a.OfferedBy == "self" && len(a.Slots) == 2 && a.Slots[0] == first && a.Slots[1] == second
}
