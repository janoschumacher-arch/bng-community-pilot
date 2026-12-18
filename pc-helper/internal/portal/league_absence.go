package portal

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// The two arrival times are compared only within one authenticated command.
// A report opens a hearing. It makes no claim about which side was absent.
type absenceSelection struct {
	scheduleIdentity
	appointmentAttendance
}

func (p personalTitleReply) linkAttendance(s *personalSnapshot, token string, id *scheduleIdentity) {
	title := s.view.Title
	d := title.Appointment
	a, valid := d.readAttendance(id, p.Appointment)
	if valid && !title.UnderReview {
		d.linkPresence(token, id, a)
	}
	if a.grace == 0 || a.grace >= d.Deadline {
		return
	}
	d.AbsenceFrom = a.grace
	var data struct{ AbsenceAvailable json.RawMessage }
	if !valid || json.Unmarshal(p.Appointment, &data) != nil {
		return
	}
	until, consistent := p.absenceCase(id, a.grace)
	if !consistent {
		return
	}
	if title.UnderReview {
		if d.Ready || until == 0 || data.AbsenceAvailable != nil && string(data.AbsenceAvailable) != "false" {
			return
		}
		d.AbsenceReported, d.StatementUntil = true, until
	} else {
		// Only the portal knows its current time. Older versions ignore the
		// appointment parameter and must never receive an absence report.
		if !d.Ready || string(data.AbsenceAvailable) != "true" || until != 0 {
			return
		}
		mac := hmac.New(sha256.New, []byte(token))
		if json.NewEncoder(mac).Encode([]any{"bngpilot/league-absence/v1", id, p.Own, p.Pair, p.Appointment}) != nil {
			return
		}
		d.AbsenceRef = hex.EncodeToString(mac.Sum(nil))
	}
	s.absence = &absenceSelection{*id, a}
}

// Only one matching private case can establish that this particular
// appointment is under review. Do not copy statements or a case ID into
// the desktop projection. Other proceedings may coexist on the account.
func (p personalTitleReply) absenceCase(id *scheduleIdentity, grace int64) (int64, bool) {
	if p.Cases == nil {
		return 0, true
	}
	var cases []json.RawMessage
	if json.Unmarshal(p.Cases, &cases) != nil || cases == nil {
		return 0, false
	}
	var until int64
	for _, raw := range cases {
		var item struct{ Subject string }
		if json.Unmarshal(raw, &item) != nil {
			return 0, false
		}
		if item.Subject != id.Duel {
			continue
		}
		var c struct {
			Category, Reason        string
			Parties                 []int64
			Opened, HeardUntil, Due int64
			Reviewer                bool
		}
		if until != 0 || json.Unmarshal(raw, &c) != nil || c.Reviewer || c.Category != "schedule" ||
			c.Reason != "Gemeldetes Nichterscheinen" || !slices.Equal(c.Parties, []int64{id.A, id.B}) ||
			c.Opened < grace || c.Opened >= id.Deadline || c.HeardUntil <= c.Opened ||
			c.Due <= c.HeardUntil || c.Due > 8640000000000000 {
			return 0, false
		}
		until = c.HeardUntil
	}
	return until, true
}

func (s *personalSnapshot) confirmsAbsence(before *personalSnapshot) bool {
	d, next := before.view.Title.Appointment, s.view.Title.Appointment
	return s.view.Title.UnderReview && s.absence != nil && before.absence != nil && *s.absence == *before.absence &&
		next != nil && next.AbsenceReported && next.StatementUntil > next.AbsenceFrom && next.AbsenceRef == "" &&
		!next.Ready && !next.Series && !next.AgreedNow && !next.Mediation && next.Selected == d.Selected &&
		next.First == d.First && next.OfferedBy == d.OfferedBy && slices.Equal(next.Slots, d.Slots)
}
