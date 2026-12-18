package portal

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"
	_ "time/tzdata" // The Windows helper must also work without a zoneinfo installation.
)

var ErrLeagueScheduleInput = errors.New("Wähle zwei eindeutige Berliner Uhrzeiten an verschiedenen Tagen nach der Antwortfrist und vor der Austragungsfrist.")
var ErrLeagueMediateEarly = errors.New("Die Terminfindung läuft noch. Beachte die Uhrzeit für die Vermittlung.")

// ScheduleTimes accepts exactly two Berlin wall-clock minutes. System time,
// the PC's time zone and the portal's display zone do not enter this conversion.
func ScheduleTimes(slot1, slot2 string) (int64, int64, bool) {
	const layout = "2006-01-02T15:04"
	if len(slot1) != len(layout) || len(slot2) != len(layout) || slot1[:10] == slot2[:10] {
		return 0, 0, false
	}
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return 0, 0, false
	}
	minute := func(raw string) int64 {
		wall, err := time.Parse(layout, raw)
		if err != nil {
			return 0
		}
		// Try both offsets bordering a possible DST transition. A skipped
		// minute has no round trip, a repeated minute has two distinct ones.
		var match int64
		for _, delta := range []time.Duration{-24 * time.Hour, 24 * time.Hour} {
			_, offset := wall.Add(delta).In(zone).Zone()
			at := wall.Add(-time.Duration(offset) * time.Second)
			if at.In(zone).Format(layout) != raw {
				continue
			}
			if match != 0 && match != at.UnixMilli() {
				return 0
			}
			match = at.UnixMilli()
		}
		return match
	}
	a, b := minute(slot1), minute(slot2)
	if a <= 0 || b <= 0 || a == b {
		return 0, 0, false
	}
	return a, b, true
}

// Only the fields that must remain fixed across a successful operation.
// The signature additionally binds both complete, variable appointment
// objects, including the offer order, mediation and the proposing player.
type scheduleIdentity struct {
	Mode, Race, Duel, Name, Zone  string
	Player, A, B, Holder          int64
	Qualifier, Reserved           bool
	When, Deadline, Offer, Answer int64
}

func (p personalTitleReply) linkSchedule(s *personalSnapshot, token string) {
	v, o := s.view.Title, p.Own
	d := v.Appointment
	if d == nil || v.Phase != "assigned" || !v.Participant || v.Alternate || v.Qualifying ||
		v.DefensePaused || v.VacationUntil != 0 || !idPattern.MatchString(p.Race) ||
		o.Available == nil || !*o.Available || o.Allowed == nil || *o.Allowed == s.view.Champion ||
		o.ReturningTitle == nil || *o.ReturningTitle || o.WaitingForReturn == nil || *o.WaitingForReturn ||
		o.ProtectedUntil == nil || *o.ProtectedUntil != v.ProtectedUntil || o.ReservedUntil != nil ||
		o.Banned == nil || *o.Banned < 0 || *o.Banned > 8640000000000000 {
		return
	}
	// The defending champion and a seeded finalist have no application
	// in this draw. The champion is never allowed to apply for their title.
	if s.view.Champion || v.IsReserved {
		if string(o.Status) != "null" {
			return
		}
	} else if v.Status != "yes" {
		return
	}
	// titleRoles and appointment already verified these fields against
	// the private assignment, including the caller's side and official flag.
	var pair struct {
		ID, Series string
		A, B       int64
	}
	if json.Unmarshal(p.Pair, &pair) != nil || pair.ID == p.Race {
		return
	}
	holder, _ := personalNumber(p.Champion)
	id := &scheduleIdentity{
		Mode: p.Mode, Race: p.Race, Duel: pair.ID, Name: s.profile.Player.Name, Zone: o.Zone,
		Player: s.profile.Player.ID, A: pair.A, B: pair.B, Holder: holder, Qualifier: d.Qualifier, Reserved: v.IsReserved,
		When: d.When, Deadline: d.Deadline, Offer: d.Offer, Answer: d.Answer,
	}
	// A review may expose the hearing deadline, never a pending instant
	// agreement. Validate both arrivals without publishing them on this path.
	immediate := d
	if v.UnderReview {
		private := *d
		immediate = &private
	}
	canNow, valid := immediate.readImmediate(id, p.Appointment)
	if !valid {
		return
	}
	if !d.Series && d.Selected != 0 && !d.Mediation && !immediate.AgreedNow {
		p.linkAttendance(s, token, id)
	}
	if v.UnderReview {
		return // only the private confirmation above is available during review
	}
	s.schedule = id
	if d.Series || d.Selected != 0 || d.Ready {
		if d.Selected != 0 && !d.Mediation {
			switch {
			case d.Series && !d.Ready && pair.Series != pair.ID && pair.Series != p.Race:
				s.series = pair.Series
				d.OpenRef = s.titleSeriesRef(token, "open", "")
			case d.Ready && !d.Series:
				d.PrepareRef = s.titleSeriesRef(token, "prepare", "")
			}
		}
		return // still usable for a read-back after acceptance
	}
	sign := func(action string, slot int64) string {
		mac := hmac.New(sha256.New, []byte(token))
		if err := json.NewEncoder(mac).Encode([]any{"bngpilot/league-schedule/v1", action, slot,
			s.schedule, o, p.Pair, p.Appointment}); err != nil {
			return ""
		}
		return hex.EncodeToString(mac.Sum(nil))
	}
	if d.First && d.OfferedBy == "" || !d.First && d.OfferedBy == "other" {
		d.ProposeRef = sign("propose", 0)
	}
	if d.OfferedBy == "other" && len(d.Slots) == 2 {
		a, b := sign("accept", d.Slots[0]), sign("accept", d.Slots[1])
		if a != "" && b != "" && a != b {
			d.AcceptRefs = []string{a, b}
		}
	}
	if canNow {
		d.NowRef = sign("now", 0)
	}
	if !d.Mediation && d.mediate != 0 {
		d.MediateRef = sign("mediate", 0)
		d.MediateFrom = d.mediate
		switch {
		case d.First && d.OfferedBy == "other" || !d.First && d.OfferedBy == "self":
			// Either player may ask immediately after B's counteroffer.
			d.MediateFrom = d.When
		case !d.First && d.OfferedBy == "":
			d.MediateFrom = d.Offer
		}
	}
}

// LeagueSchedule accepts a signed choice, never an ID or an arbitrary
// timestamp for acceptance. The portal alone evaluates its current clock.
func (c *Client) LeagueSchedule(ctx context.Context, token, account, mode, action, ref, slot1, slot2 string) (*LeaguePersonal, error) {
	if !ValidTitleRef(ref) || !slices.Contains([]string{"propose", "accept", "now", "present", "mediate", "absence"}, action) ||
		action != "propose" && (slot1 != "" || slot2 != "") {
		return nil, c.protocol("ungültige Terminauswahl")
	}
	var first, second int64
	if action == "propose" {
		var ok bool
		first, second, ok = ScheduleTimes(slot1, slot2)
		if !ok {
			return nil, ErrLeagueScheduleInput
		}
	}
	before, err := c.readPersonal(ctx, token, account, mode)
	if err != nil {
		return nil, err
	}
	id, d := before.schedule, before.view.Title.Appointment
	if id == nil || d == nil {
		return nil, ErrLeagueTitleChanged
	}
	body := map[string]string{"mode": mode, "action": action, "race": id.Race, "duel": id.Duel}
	var selected int64
	switch action {
	case "absence":
		if before.absence == nil || !hmac.Equal([]byte(d.AbsenceRef), []byte(ref)) {
			return nil, ErrLeagueTitleChanged
		}
		body["appointment"] = strconv.FormatInt(d.Selected, 10)
	case "mediate":
		if !hmac.Equal([]byte(d.MediateRef), []byte(ref)) {
			return nil, ErrLeagueTitleChanged
		}
	case "present":
		if !hmac.Equal([]byte(d.PresentRef), []byte(ref)) {
			return nil, ErrLeagueTitleChanged
		}
		selected = d.Selected
	case "now":
		if !hmac.Equal([]byte(d.NowRef), []byte(ref)) {
			return nil, ErrLeagueTitleChanged
		}
	case "propose":
		if !hmac.Equal([]byte(d.ProposeRef), []byte(ref)) {
			return nil, ErrLeagueTitleChanged
		}
		if min(first, second) <= d.Answer || max(first, second) >= d.Deadline {
			return nil, ErrLeagueScheduleInput
		}
		body["slot1"] = time.UnixMilli(first).UTC().Format(time.RFC3339)
		body["slot2"] = time.UnixMilli(second).UTC().Format(time.RFC3339)
	case "accept":
		for i, choice := range d.AcceptRefs {
			if hmac.Equal([]byte(choice), []byte(ref)) {
				selected = d.Slots[i]
			}
		}
		if selected == 0 {
			return nil, ErrLeagueTitleChanged
		}
		body["appointment"] = strconv.FormatInt(selected, 10)
	}
	after, err := c.postTitle(ctx, token, account, mode, body)
	if err != nil {
		if action == "present" && !d.Ready && scheduleConflict(err, "Der Termin steht noch nicht unmittelbar an.") ||
			action == "mediate" && scheduleConflict(err, "Die Terminfindung läuft noch.") {
			return nil, c.checkEarlySchedule(ctx, token, account, mode, action, ref)
		}
		return nil, err
	}
	if action == "absence" {
		if !after.confirmsAbsence(before) {
			return nil, ErrLeagueTitleUnconfirmed
		}
		return &after.view, nil
	}
	next := after.view.Title.Appointment
	if after.schedule == nil || *after.schedule != *id || next == nil || next.Series ||
		action != "now" && (next.Selected != selected || next.AgreedNow) {
		return nil, ErrLeagueTitleUnconfirmed
	}
	switch action {
	case "mediate":
		if !next.Mediation || next.Ready || next.mediate != d.mediate || next.First != d.First ||
			next.OfferedBy != d.OfferedBy || !slices.Equal(next.Slots, d.Slots) {
			return nil, ErrLeagueTitleUnconfirmed
		}
	case "present":
		if next.PresentAt == 0 || next.PresentRef != "" || next.PresentFrom != d.PresentFrom ||
			d.Ready && !next.Ready || next.OfferedBy != d.OfferedBy || !slices.Equal(next.Slots, d.Slots) {
			return nil, ErrLeagueTitleUnconfirmed
		}
	case "now":
		if !next.confirmsNow(d) {
			return nil, ErrLeagueTitleUnconfirmed
		}
	case "propose":
		if next.OfferedBy != "self" || next.Mediation != d.Mediation || !slices.Equal(next.Slots, []int64{first, second}) {
			return nil, ErrLeagueTitleUnconfirmed
		}
	case "accept":
		if next.OfferedBy != "other" || next.Mediation || !slices.Equal(next.Slots, d.Slots) {
			return nil, ErrLeagueTitleUnconfirmed
		}
	}
	return &after.view, nil
}

func scheduleConflict(err error, message string) bool {
	var api *APIError
	return !errors.Is(err, ErrLeagueTitleUnconfirmed) && errors.As(err, &api) &&
		api.Status == http.StatusConflict && api.Message == message
}

// title-time uses the same conflict for a closed or changed appointment
// as for an early request. Read once, never retry the write.
func (c *Client) checkEarlySchedule(ctx context.Context, token, account, mode, action, ref string) error {
	s, err := c.readPersonal(ctx, token, account, mode)
	if err != nil {
		return err
	}
	d := s.view.Title.Appointment
	if d == nil || d.Ready {
		return ErrLeagueTitleChanged
	}
	if action == "present" && hmac.Equal([]byte(d.PresentRef), []byte(ref)) {
		return ErrLeaguePresenceEarly
	}
	// A counteroffer requires no waiting period, even on the portal.
	if action == "mediate" && d.MediateFrom > d.When && hmac.Equal([]byte(d.MediateRef), []byte(ref)) {
		return ErrLeagueMediateEarly
	}
	return ErrLeagueTitleChanged
}
