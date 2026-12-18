package portal

import "encoding/json"

// LeagueAppointment exposes dates, the caller's own attendance and
// opaque choices. No identifiers, other attendance or timeline leave it.
type LeagueAppointment struct {
	Qualifier bool    `json:"qualifier"`
	Ready     bool    `json:"ready"`
	Series    bool    `json:"series"`
	First     bool    `json:"first"`
	Mediation bool    `json:"mediation"`
	When      int64   `json:"when"`
	Deadline  int64   `json:"deadline"`
	Offer     int64   `json:"offer"`
	Answer    int64   `json:"answer"`
	Selected  int64   `json:"selected"`
	OfferedBy string  `json:"offeredBy"`
	Slots     []int64 `json:"slots"`

	ProposeRef      string   `json:"proposeRef,omitempty"`
	AcceptRefs      []string `json:"acceptRefs,omitempty"`
	PrepareRef      string   `json:"prepareRef,omitempty"`
	OpenRef         string   `json:"openRef,omitempty"`
	NowRef          string   `json:"nowRef,omitempty"`
	OwnNow          int64    `json:"ownNow,omitempty"`
	OtherNow        int64    `json:"otherNow,omitempty"`
	AgreedNow       bool     `json:"agreedNow,omitempty"`
	PresentFrom     int64    `json:"presentFrom,omitempty"`
	PresentAt       int64    `json:"presentAt,omitempty"`
	PresentRef      string   `json:"presentRef,omitempty"`
	MediateFrom     int64    `json:"mediateFrom,omitempty"`
	MediateRef      string   `json:"mediateRef,omitempty"`
	AbsenceFrom     int64    `json:"absenceFrom,omitempty"`
	AbsenceRef      string   `json:"absenceRef,omitempty"`
	AbsenceReported bool     `json:"absenceReported,omitempty"`
	StatementUntil  int64    `json:"statementUntil,omitempty"`

	mediate int64 // Unadjusted portal deadline for checking the reply.
}

// These fields occur in both titles.launch and the private assignment.
type appointmentFields struct {
	Qualifier      *bool
	When, Deadline int64
	Series         json.RawMessage
}

// Called only after titleRoles has matched both assignment IDs, both
// players and the participant/official flags. Keep a partial legacy reply
// readable as a title status, without inventing dates or an appointment.
func (p personalTitleReply) appointment(player, a, b int64, review bool) *LeagueAppointment {
	var pair struct {
		appointmentFields
		Ready *bool
	}
	var d struct {
		appointmentFields
		Selected, OfferedBy, Mediation json.RawMessage
		Slots                          []int64
		Pause                          int64
		Timing                         struct {
			Offer, Answer int64
			Mediate       json.RawMessage
		}
	}
	if json.Unmarshal(p.Pair, &pair) != nil || json.Unmarshal(p.Appointment, &d) != nil ||
		pair.Ready == nil || pair.Qualifier == nil || d.Qualifier == nil || *pair.Qualifier != *d.Qualifier ||
		pair.When != d.When || pair.Deadline != d.Deadline || string(pair.Series) != string(d.Series) {
		return nil
	}
	series := string(d.Series) != "null"
	if series {
		var id string
		if json.Unmarshal(d.Series, &id) != nil || !idPattern.MatchString(id) {
			return nil
		}
	}
	// Mediation is absent on a fresh assignment. An explicit null, or
	// any value other than the portal's booleans, is not an initial state.
	mediation := string(d.Mediation) == "true"
	if d.Mediation != nil && !mediation && string(d.Mediation) != "false" {
		return nil
	}
	offer, answer := d.Timing.Offer, d.Timing.Answer
	if d.When <= 0 || d.Deadline > 8640000000000000 || d.When >= d.Deadline ||
		d.Pause < 0 || d.Pause >= d.Deadline-d.When || offer <= d.When+d.Pause || answer <= offer || answer >= d.Deadline {
		return nil
	}
	selected, valid := personalNumber(d.Selected)
	// A mediated or immediate agreement can supersede both proposals.
	// A technical rescheduling can keep a series while clearing its date.
	if !valid || selected != 0 && (selected < d.When || selected >= d.Deadline || mediation) ||
		series && selected == 0 && !mediation || *pair.Ready && (review || series || selected == 0) {
		return nil
	}
	by, valid := personalNumber(d.OfferedBy)
	if !valid || d.Slots == nil || by == 0 && len(d.Slots) != 0 || by != 0 && len(d.Slots) != 2 {
		return nil
	}
	offeredBy := ""
	if by != 0 {
		// The input order is meaningful. A review can shift the current
		// answer deadline after proposals have already been recorded.
		if by != a && by != b || d.Slots[0] == d.Slots[1] {
			return nil
		}
		for _, at := range d.Slots {
			if at <= answer-d.Pause || at >= d.Deadline {
				return nil
			}
		}
		offeredBy = "other"
		if by == player {
			offeredBy = "self"
		}
	}
	// Older pilots may lack this independent deadline. A malformed value
	// must not prevent proposing dates or accepting an existing offer.
	mediate, ok := personalNumber(d.Timing.Mediate)
	if !ok || mediate < offer || mediate >= d.Deadline {
		mediate = 0
	}
	return &LeagueAppointment{
		Qualifier: *d.Qualifier, Ready: *pair.Ready, Series: series, First: player == a, Mediation: mediation,
		When: d.When, Deadline: d.Deadline, Offer: offer, Answer: answer, Selected: selected,
		OfferedBy: offeredBy, Slots: d.Slots, mediate: mediate,
	}
}
