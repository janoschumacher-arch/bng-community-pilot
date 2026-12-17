package portal

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
)

var ErrLeaguePresenceEarly = errors.New("Der Termin steht noch nicht unmittelbar an. Beachte die Uhrzeit für die Anwesenheitsmeldung.")

// The portal publishes the end of the waiting period. The same interval
// before the appointment opens attendance. Never use the PC's clock or
// assume that every mode is configured for the default fifteen minutes.
func (d *LeagueAppointment) linkPresence(token string, id *scheduleIdentity, raw json.RawMessage) {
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
	d.PresentFrom, d.PresentAt = from, own
	if own != 0 {
		return
	}
	// Both players may use their own view independently. The other
	// player's arrival and crossing the start time don't change the date.
	mac := hmac.New(sha256.New, []byte(token))
	if json.NewEncoder(mac).Encode([]any{"bngpilot/league-presence/v1", id, from,
		d.Selected, d.OfferedBy, d.Slots}) == nil {
		d.PresentRef = hex.EncodeToString(mac.Sum(nil))
	}
}

func earlyPresenceRejection(err error) bool {
	var api *APIError
	return !errors.Is(err, ErrLeagueTitleUnconfirmed) && errors.As(err, &api) &&
		api.Status == http.StatusConflict && api.Message == "Der Termin steht noch nicht unmittelbar an."
}

// title-time also reports this conflict when a selected date was cleared.
// Read once to distinguish it, without repeating the write.
func (c *Client) checkEarlyPresence(ctx context.Context, token, account, mode, ref string) error {
	s, err := c.readPersonal(ctx, token, account, mode)
	if err != nil {
		return err
	}
	d := s.view.Title.Appointment
	if d == nil || d.Ready || !hmac.Equal([]byte(d.PresentRef), []byte(ref)) {
		return ErrLeagueTitleChanged
	}
	return ErrLeaguePresenceEarly
}
