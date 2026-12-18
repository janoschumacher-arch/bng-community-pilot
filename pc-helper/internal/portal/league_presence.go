package portal

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
)

var ErrLeaguePresenceEarly = errors.New("Der Termin steht noch nicht unmittelbar an. Beachte die Uhrzeit für die Anwesenheitsmeldung.")

// Keep the other arrival private even when the portal supplies both.
type appointmentAttendance struct {
	from, grace, own, other int64
}

// The portal publishes the end of the waiting period. The same interval
// before the appointment opens attendance. Never use the PC's clock or
// assume that every mode is configured for the default fifteen minutes.
func (d *LeagueAppointment) readAttendance(id *scheduleIdentity, raw json.RawMessage) (a appointmentAttendance, valid bool) {
	var data struct {
		Timing             struct{ Grace int64 }
		Present, AgreedNow json.RawMessage
	}
	if json.Unmarshal(raw, &data) != nil || data.AgreedNow != nil && string(data.AgreedNow) != "false" ||
		data.Timing.Grace < d.Selected || data.Timing.Grace > 8640000000000000 {
		return
	}
	from := d.Selected - (data.Timing.Grace - d.Selected)
	if from <= 0 {
		return
	}
	a.from, a.grace = from, data.Timing.Grace
	// Reject aliases, duplicate keys, unknown players and invalid entries
	// on either side. An omitted object is not proof of absence.
	reader := json.NewDecoder(bytes.NewReader(data.Present))
	if tok, err := reader.Token(); err != nil || tok != json.Delim('{') {
		return
	}
	var own, other int64
	for reader.More() {
		key, err := reader.Token()
		var at int64
		if err != nil || reader.Decode(&at) != nil || at < max(from, d.When) || at >= d.Deadline {
			return
		}
		switch key {
		case strconv.FormatInt(id.Player, 10):
			if own != 0 {
				return
			}
			own = at
		case strconv.FormatInt(id.rivalID(), 10):
			if other != 0 {
				return
			}
			other = at
		default:
			return
		}
	}
	if tok, err := reader.Token(); err != nil || tok != json.Delim('}') {
		return
	}
	a.own, a.other = own, other
	return a, true
}

func (d *LeagueAppointment) linkPresence(token string, id *scheduleIdentity, a appointmentAttendance) {
	d.PresentFrom, d.PresentAt = a.from, a.own
	if a.own != 0 {
		return
	}
	// Both players may use their own view independently. The other
	// player's arrival and crossing the start time don't change the date.
	mac := hmac.New(sha256.New, []byte(token))
	if json.NewEncoder(mac).Encode([]any{"bngpilot/league-presence/v1", id, a.from,
		d.Selected, d.OfferedBy, d.Slots}) == nil {
		d.PresentRef = hex.EncodeToString(mac.Sum(nil))
	}
}
