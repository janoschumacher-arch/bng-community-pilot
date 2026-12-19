package clientapp

import (
	"context"
	"errors"
	"time"

	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/session"
)

type interruptAPI interface {
	PlanInterrupt(ctx context.Context, token, account, mode, id string) (*portal.InterruptPlan, error)
	InterruptRound(ctx context.Context, token, account string, plan portal.InterruptPlan, beforeSend func() bool) (*portal.Interruption, error)
}

type interruptOffer struct {
	revision uint64
	ref      string
	plan     portal.InterruptPlan
}

const interruptBlocked = "Prüfe zuerst laufende Spiele und gespeicherte Ergebnisse."

type cancelSelection struct {
	state    string
	revision uint64
}

// CancelGuest binds the guest's choice to the state shown by the list or
// detail view. In particular, a reservation is not consent to stop a game.
func (c *Controller) CancelGuest(id, state string, accountRevision uint64) Snapshot {
	if accountRevision == 0 || state != "reserved" && state != portal.StatePaired {
		return c.localActionError("Entscheidung wird vorbereitet …", portal.ErrInterruptChanged.Error())
	}
	return c.decision(id, portal.DecisionCancel, nil, &cancelSelection{state: state, revision: accountRevision})
}

func (m MatchView) cancellableBy(player, state string) bool {
	return m.State == state && (state == "reserved" || state == portal.StatePaired) &&
		m.Game != "" && ownGuest(player, m.Role, m.Host, m.Opponent) && hasAction(m.Actions, portal.DecisionCancel) &&
		m.Winner == nil && m.Seconds == nil && m.PCWinner == nil && m.PCSeconds == nil &&
		!m.AppPaired && m.HostUntil == "" && (m.HostState == "" || state == portal.StatePaired && m.HostState == portal.PresenceClosed)
}

var errReservationTaken = errors.New(reservationTaken)

// Return the verified round and the state selected by the guest for
// reconciliation. A choice may refer to an older round absent from Home.
func (c *Controller) cancelMatch(stored session.Session, id string, card MatchView, choice *cancelSelection) (MatchView, error) {
	state := card.State
	if choice != nil {
		state = choice.state
	} else if card.ID == "" {
		return MatchView{}, portal.ErrInterruptChanged
	}
	if card.ID == id && state == "reserved" && card.State == portal.StatePaired {
		card.State = state
		return card, errReservationTaken
	}
	if card.ID != "" && (card.ID != id || !card.cancellableBy(stored.Player, state)) {
		return MatchView{}, portal.ErrInterruptChanged
	}

	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	api, ok := c.portal.(communityAPI)
	if !ok {
		// Minimal adapters cannot establish a detail selection or exclude
		// a league series. Only a known reservation can be cancelled.
		if choice != nil || state != "reserved" {
			return MatchView{}, portal.ErrInterruptChanged
		}
		_, err := c.submitGuestDecision(ctx, stored, id, portal.DecisionCancel, "")
		return card, err
	}
	data, err := api.Community(ctx, stored.Token, portal.CommunityRequest{Action: "match", ID: id})
	if err != nil {
		return card, err
	}
	m := data.Match
	if m == nil || m.ID != id {
		return MatchView{}, portal.ErrInterruptChanged
	}
	c.rememberGuestRef(stored, m)
	fresh := matchView(*m)
	if card.ID != "" && !card.sameGuestRound(fresh) {
		return MatchView{}, portal.ErrInterruptChanged
	}
	if state == "reserved" && fresh.State == portal.StatePaired && ownGuest(stored.Player, m.Role, m.Host, m.Opponent) {
		fresh.State = state
		return fresh, errReservationTaken
	}
	if !fresh.cancellableBy(stored.Player, state) {
		return MatchView{}, portal.ErrInterruptChanged
	}
	if state == portal.StatePaired {
		series, ok := c.portal.(seriesAPI)
		if !ok {
			return MatchView{}, portal.ErrInterruptChanged
		}
		s, err := series.RoundSeries(ctx, stored.Token, m.Mode, id)
		if err != nil {
			return fresh, err
		}
		if s != nil || !c.runtime.handoff.TryLock() {
			return MatchView{}, portal.ErrInterruptChanged
		}
		defer c.runtime.handoff.Unlock()
		if !c.interruptIdle(ctx, id) {
			return MatchView{}, portal.ErrInterruptChanged
		}
	}
	if ctx.Err() != nil || choice != nil && !c.activeAccountRevision(stored, choice.revision) {
		return MatchView{}, portal.ErrInterruptChanged
	}
	_, err = c.submitGuestDecision(ctx, stored, id, portal.DecisionCancel, m.DecisionRef)
	return fresh, err
}

// Home is an additional consistency check. The adapter reads the exact
// round before and after submission. An older cancelled match can leave
// the recent window, but a conflicting Home entry must never be ignored.
func (c *Controller) interruptCard(id, mode string, card *portal.TitleMatch, closed bool) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.verifiedMatches[id] {
		return false
	}
	found := false
	for _, m := range c.matches {
		if m.ID != id {
			continue
		}
		if found || m.Mode != mode || m.AppPaired || m.Winner != nil || m.Seconds != nil ||
			m.PCWinner != nil || m.PCSeconds != nil || m.HostUntil != "" ||
			m.HostState != "" && m.HostState != portal.PresenceClosed {
			return false
		}
		if card != nil && (card.ID != id || card.Game != m.Game || card.Host != m.Host ||
			card.Opponent != m.Opponent || card.Role != m.Role || card.Tournament != m.Tournament ||
			card.Server != m.Server || card.Room != m.Room) {
			return false
		}
		if closed {
			if m.State != "cancelled" {
				return false
			}
		} else {
			expires, err := time.Parse(time.RFC3339Nano, m.Expires)
			if m.State != portal.StatePaired || err != nil || !expires.After(c.runtime.now()) {
				return false
			}
		}
		found = true
	}
	return found || closed
}

// Check the durable ledger, including results hidden from the current
// account. A failed process scan is not evidence that the game has exited.
func (c *Controller) interruptIdle(ctx context.Context, id string) bool {
	r := &c.runtime
	if !r.enabled {
		return false
	}
	r.transition.Lock()
	defer r.transition.Unlock()
	if r.wrapperDone != nil {
		select {
		case <-r.wrapperDone:
		default:
			return false
		}
	}
	r.mu.Lock()
	clear := r.observation == nil && r.presence == nil && r.networkPair == "" && c.reportSlotAvailableLocked(id, "", true)
	r.mu.Unlock()
	if !clear {
		return false
	}
	running, err := r.processes.Running(ctx)
	return err == nil && len(running) == 0 && ctx.Err() == nil
}

func (c *Controller) leagueInterrupt(q portal.CommunityRequest) CommunityReply {
	const unavailable = "Dieses Portal bietet keine Ligaansicht an."
	api, ok := c.portal.(interruptAPI)
	if !ok {
		return CommunityReply{Error: unavailable}
	}
	writing := q.Action == "league-interrupt"
	want := portal.CommunityRequest{Action: q.Action, Mode: q.Mode, AccountRevision: q.AccountRevision}
	status, done := "Runde wird geprüft …", "Runde geprüft."
	if writing {
		want.Ref = q.Ref
		status, done = "Abbruch wird gemeldet …", "Serie pausiert."
	} else {
		want.ID = q.ID
	}
	changed := portal.ErrInterruptChanged.Error()
	unconfirmed := portal.ErrInterruptUnconfirmed.Error()
	if q != want || q.AccountRevision == 0 || q.Mode != "bng" && q.Mode != "roper" ||
		writing && !portal.ValidTitleRef(q.Ref) || !writing && !matchIDPattern.MatchString(q.ID) {
		return CommunityReply{Error: changed}
	}
	if !c.beginAction(status) {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(msg string) CommunityReply {
		c.finish("Abbruch nicht bestätigt.", msg)
		return CommunityReply{Error: msg}
	}
	stored, restored, signedIn := c.session()
	active := func() bool { return c.activeAccountRevision(stored, q.AccountRevision) }
	if !signedIn || stored.Player == "" || !active() {
		return fail(changed)
	}
	ctx, cancel := context.WithTimeout(c.ctx, 25*time.Second)
	defer cancel()
	failed := func(err error) CommunityReply {
		switch {
		case !active():
			return fail(changed)
		case unauthorized(err):
			return CommunityReply{Error: c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.").Error}
		case errors.Is(err, portal.ErrInterruptUnconfirmed):
			return fail(unconfirmed)
		case errors.Is(err, portal.ErrInterruptChanged):
			return fail(changed)
		default:
			return fail(communityError(q.Action, err))
		}
	}
	data := portal.CommunityData{Version: 1, Action: q.Action}
	if !writing {
		c.interruptOffer = nil
		if !c.interruptIdle(ctx, q.ID) {
			return fail(interruptBlocked)
		}
		if !c.interruptCard(q.ID, q.Mode, nil, false) {
			return fail(changed)
		}
		plan, err := api.PlanInterrupt(ctx, stored.Token, stored.Player, q.Mode, q.ID)
		if err != nil {
			return failed(err)
		}
		if plan == nil {
			return fail(unavailable)
		}
		if !active() || ctx.Err() != nil || !plan.ValidChoice(stored.Player, q.Mode) ||
			!c.interruptCard(q.ID, q.Mode, &plan.Round, false) {
			return fail(changed)
		}
		ref := leagueChoiceRef()
		if ref == "" {
			return fail(changed)
		}
		c.interruptOffer = &interruptOffer{q.AccountRevision, ref, *plan}
		view := *plan
		view.Ref = ref
		data.InterruptPlan = &view
	} else {
		offer := c.interruptOffer
		if offer == nil || offer.revision != q.AccountRevision || offer.ref != q.Ref || offer.plan.Series.Mode != q.Mode {
			return fail(changed)
		}
		// Burn the reference even when the write fails or its reply is lost.
		c.interruptOffer = nil
		plan := offer.plan
		id := plan.Round.ID
		if !c.interruptIdle(ctx, id) {
			return fail(interruptBlocked)
		}
		if !c.interruptCard(id, q.Mode, &plan.Round, false) {
			return fail(changed)
		}
		// Do not hold transition, the account mutex or the result ledger
		// across HTTP. Exclude launches only from final preflight through
		// reconciliation, including guest launches with no observer.
		locked, blocked := false, false
		result, err := api.InterruptRound(ctx, stored.Token, stored.Player, plan, func() bool {
			if locked || !c.runtime.handoff.TryLock() {
				blocked = true
				return false
			}
			locked = true
			blocked = !c.interruptIdle(ctx, id)
			return !blocked && active() && c.interruptCard(id, q.Mode, &plan.Round, false)
		})
		if locked {
			c.runtime.handoff.Unlock()
		}
		if blocked {
			return fail(interruptBlocked)
		}
		if err != nil {
			return failed(err)
		}
		if !locked || result == nil || !result.Confirms(plan) || !active() || ctx.Err() != nil {
			return fail(unconfirmed)
		}
		if _, err = c.accountHome(stored, restored); err != nil {
			return failed(errors.Join(portal.ErrInterruptUnconfirmed, err))
		}
		if !active() || ctx.Err() != nil || !c.interruptCard(id, q.Mode, &plan.Round, true) {
			return fail(unconfirmed)
		}
		c.resumeOffers = nil
		if result.State == "review" {
			done = "Die Liga prüft den Abbruch."
		}
		data.Interruption = result
	}
	c.finish(done, "")
	return CommunityReply{Message: done, Data: data}
}
