package portal

import (
	"encoding/json"
	"slices"
	"strconv"
)

const immediateWindow = 15 * 60 * 1000

// readImmediate returns whether "now" is available and whether the
// assignment is consistent. A legacy reply without immediate still
// supports the existing proposal, acceptance and series operations.
func (d *LeagueAppointment) readImmediate(id *scheduleIdentity, raw json.RawMessage) (bool, bool) {
	var data struct {
		Immediate, AgreedNow, Present json.RawMessage
	}
	if json.Unmarshal(raw, &data) != nil {
		return false, false
	}
	if data.Immediate == nil {
		return false, true
	}
	var votes []struct{ ID, At int64 }
	agreed := string(data.AgreedNow) == "true"
	if json.Unmarshal(data.Immediate, &votes) != nil || votes == nil || len(votes) > 2 ||
		data.AgreedNow != nil && !agreed && string(data.AgreedNow) != "false" {
		return false, false
	}
	var own, other int64
	for i, vote := range votes {
		if vote.At < d.When || vote.At >= d.Deadline || vote.ID != id.A && vote.ID != id.B ||
			i > 0 && (votes[0].ID == vote.ID || vote.At < votes[0].At || vote.At-votes[0].At >= immediateWindow) {
			return false, false
		}
		if vote.ID == id.Player {
			own = vote.At
		} else {
			other = vote.At
		}
	}
	if len(votes) == 2 {
		// title-time records both arrivals at the second vote, even when
		// the first participant had already waited several minutes.
		var present map[string]int64
		if !agreed || d.Mediation || d.Selected != votes[1].At ||
			json.Unmarshal(data.Present, &present) != nil || len(present) != 2 ||
			present[strconv.FormatInt(id.A, 10)] != d.Selected || present[strconv.FormatInt(id.B, 10)] != d.Selected {
			return false, false
		}
		d.OwnNow, d.OtherNow, d.AgreedNow = own, other, true
		return false, true
	}
	// A normal appointment can supersede one pending vote. Rescheduling
	// clears immediate but may retain a previous agreedNow marker.
	if d.Mediation || d.Selected != 0 || d.Series || d.Ready {
		return false, true
	}
	if agreed {
		return false, false
	}
	// The server expires old votes only during POST. Its current time
	// cannot be reconstructed from a profile read or the PC clock.
	d.OwnNow, d.OtherNow = own, other
	return true, true
}

func (d *LeagueAppointment) confirmsNow(before *LeagueAppointment) bool {
	if d.OwnNow == 0 || d.Mediation || d.OfferedBy != before.OfferedBy || !slices.Equal(d.Slots, before.Slots) {
		return false
	}
	first := d.OwnNow
	if d.AgreedNow {
		if !d.Ready || !ValidTitleRef(d.PrepareRef) || d.NowRef != "" {
			return false
		}
		first = min(first, d.OtherNow)
	} else if d.OtherNow != 0 || d.Selected != 0 || d.Ready || !ValidTitleRef(d.NowRef) {
		return false
	}
	// An unexpired repeat keeps its original timestamp. Any replacement
	// (including the removal of the other vote) requires a full 15 minutes.
	continued := func(old, current int64) bool {
		return old == 0 || old == current && old == first || first-old >= immediateWindow
	}
	return continued(before.OwnNow, d.OwnNow) && continued(before.OtherNow, d.OtherNow)
}
