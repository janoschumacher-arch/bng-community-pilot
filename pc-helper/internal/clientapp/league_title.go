package clientapp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"

	"bngpilot/pc-helper/internal/portal"
)

type leagueTitleWriter interface {
	LeagueTitle(ctx context.Context, token, account, mode, action, ref string) (*portal.LeaguePersonal, error)
}

func titleChoice(action string) string {
	switch action {
	case "league-apply":
		return "apply"
	case "league-pass":
		return "pass"
	case "league-withdraw":
		return "withdraw"
	case "league-release":
		return "release"
	}
	return ""
}

func titleConfirmation(action string) string {
	switch action {
	case "league-apply":
		return "Bewerbung bestätigt."
	case "league-pass":
		return "Verzicht bestätigt."
	case "league-withdraw":
		return "Bewerbung zurückgezogen."
	case "league-release":
		return "Finalplatz freigegeben."
	}
	return ""
}

type titleOffer struct {
	revision uint64
	action   string
	key      string
	schedule *scheduleChoice
	round    *titleRoundChoice
}

func leagueChoiceRef() string {
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(nonce[:])
}

func (item titleOffer) issue(choices map[string]titleOffer) string {
	if !portal.ValidTitleRef(item.key) {
		return ""
	}
	ref := leagueChoiceRef()
	if ref == "" {
		return ""
	}
	choices[ref] = item
	return ref
}

// In an open registration apply followed by withdraw restores the exact
// original state, including the race ID. Make each displayed choice single
// use even when the adapter would again produce the same signed selection.
// Only the command semaphore accesses this map, at most two modes.
func (c *Controller) offerTitleChoices(source *portal.LeaguePersonal, revision uint64) *portal.LeaguePersonal {
	if source == nil {
		return nil
	}
	view := *source
	if c.titleOffers == nil {
		c.titleOffers = make(map[string]map[string]titleOffer)
	}
	choices := make(map[string]titleOffer)
	c.titleOffers[view.Mode] = choices
	add := func(action string, ref *string, schedule *scheduleChoice) {
		item := titleOffer{revision: revision, action: action, key: *ref, schedule: schedule}
		*ref = item.issue(choices)
	}
	t := &view.Title
	add("league-apply", &t.ApplyRef, nil)
	add("league-pass", &t.PassRef, nil)
	add("league-withdraw", &t.WithdrawRef, nil)
	add("league-release", &t.ReleaseRef, nil)
	if src := t.Appointment; src != nil {
		a := *src
		a.Slots = slices.Clone(src.Slots)
		a.ProposeRef, a.AcceptRefs, a.NowRef, a.PresentRef = "", nil, "", ""
		a.MediateFrom, a.MediateRef = 0, ""
		a.AbsenceFrom, a.AbsenceRef, a.AbsenceReported, a.StatementUntil = 0, "", false, 0
		t.Appointment = &a
		if choice := absenceStatus(t, src, &a); choice != nil {
			a.AbsenceRef = src.AbsenceRef
			add("league-absence", &a.AbsenceRef, choice)
		}
		if choice := newPresenceChoice(t, src); choice != nil {
			a.PresentRef = src.PresentRef
			add("league-present", &a.PresentRef, choice)
		}
		if !a.AgreedNow || validNowAgreement(&a) {
			offerTitleRound(t, choices, revision)
		} else {
			a.PrepareRef, a.OpenRef = "", ""
		}
		if openSchedule(t) {
			if choice := newMediationChoice(src); choice != nil {
				a.MediateFrom, a.MediateRef = src.MediateFrom, src.MediateRef
				add("league-mediate", &a.MediateRef, choice)
			}
			if validNowOffer(src) {
				a.NowRef = src.NowRef
				add("league-now", &a.NowRef, newNowChoice(src))
			}
			if (a.First && a.OfferedBy == "" && len(a.Slots) == 0) || (!a.First && a.OfferedBy == "other" && len(a.Slots) == 2) {
				a.ProposeRef = src.ProposeRef
				add("league-propose", &a.ProposeRef, newScheduleChoice(&a, 0))
			}
			if a.OfferedBy == "other" && len(a.Slots) == 2 && len(src.AcceptRefs) == 2 && src.AcceptRefs[0] != src.AcceptRefs[1] &&
				portal.ValidTitleRef(src.AcceptRefs[0]) && portal.ValidTitleRef(src.AcceptRefs[1]) {
				a.AcceptRefs = slices.Clone(src.AcceptRefs)
				for i, at := range a.Slots {
					add("league-accept", &a.AcceptRefs[i], newScheduleChoice(&a, at))
				}
			}
		}
	}
	return &view
}

// Consume the complete set before attempting the write. A timeout or
// lost acknowledgement must never leave a second executable choice.
func (c *Controller) takeTitleChoice(r portal.CommunityRequest) (titleOffer, bool) {
	item, ok := c.titleOffers[r.Mode][r.Ref]
	if !ok || item.revision != r.AccountRevision || item.action != r.Action {
		return titleOffer{}, false
	}
	delete(c.titleOffers, r.Mode)
	return item, true
}
