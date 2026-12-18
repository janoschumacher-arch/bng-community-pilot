package clientapp

import (
	"context"
	"errors"
	"slices"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

type resumeAPI interface {
	PausedSeries(ctx context.Context, token, account, mode string) ([]portal.PausedSeries, error)
	ResumeSeries(ctx context.Context, token, account string, choice portal.PausedSeries) (*portal.PausedSeries, error)
}

type resumeOffer struct {
	revision uint64
	choice   portal.PausedSeries
}

// A reload invalidates all earlier selections, even if the read fails.
// Only the command semaphore accesses the offers. Store private copies,
// independent of both the API's response and the view sent to the window.
func (c *Controller) offerResumes(account string, q portal.CommunityRequest, list []portal.PausedSeries) ([]portal.PausedSeries, error) {
	rows := slices.Clone(list)
	offers := make(map[string]resumeOffer, len(rows))
	seen := make(map[string]bool)
	for i, row := range rows {
		s := row.Series
		if !row.ValidChoice(account, q.Mode) || seen[s.ID] || seen[s.MatchID] {
			return nil, portal.ErrResumeChanged
		}
		seen[s.ID], seen[s.MatchID] = true, true
		ref := leagueChoiceRef()
		if _, used := offers[ref]; ref == "" || used {
			return nil, portal.ErrResumeChanged
		}
		offers[ref] = resumeOffer{revision: q.AccountRevision, choice: row}
		rows[i].Ref = ref
	}
	c.resumeOffers = offers
	return rows, nil
}

// The old attempt can be outside Home's recent window. The new one must
// be a unique, confirmed card for the current account before we link to it.
func (c *Controller) resumedCard(card portal.TitleMatch) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.verifiedMatches[card.ID] {
		return false
	}
	found := false
	for _, m := range c.matches {
		if m.ID != card.ID {
			continue
		}
		if found || m.Game != card.Game || m.Mode != card.Mode || m.Role != card.Role || m.State != card.State ||
			m.Host != card.Host || m.Opponent != card.Opponent || m.Tournament != card.Tournament ||
			m.Server != card.Server || m.Room != card.Room || m.AppPaired || m.HostState != "" || m.HostUntil != "" ||
			m.Winner != nil || m.Seconds != nil || m.PCWinner != nil || m.PCSeconds != nil {
			return false
		}
		found = true
	}
	return found
}

func (c *Controller) leagueResume(q portal.CommunityRequest) CommunityReply {
	const unavailable = "Dieses Portal bietet keine Ligaansicht an."
	api, ok := c.portal.(resumeAPI)
	if !ok {
		return CommunityReply{Error: unavailable}
	}
	writing := q.Action == "league-resume"
	want := portal.CommunityRequest{Action: q.Action, Mode: q.Mode, AccountRevision: q.AccountRevision}
	status, done := "Pausierte Serien werden geprüft …", "Pausierte Serien geladen."
	if writing {
		want.Ref = q.Ref
		status, done = "Fortsetzung wird geprüft …", "Runde reserviert."
	}
	if q != want || q.AccountRevision == 0 || q.Mode != "bng" && q.Mode != "roper" || writing && !portal.ValidTitleRef(q.Ref) {
		return CommunityReply{Error: portal.ErrResumeChanged.Error()}
	}
	if !c.beginAction(status) {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(msg string) CommunityReply {
		c.finish("Serie nicht bestätigt.", msg)
		return CommunityReply{Error: msg}
	}
	stored, restored, signedIn := c.session()
	active := func() bool { return c.activeAccountRevision(stored, q.AccountRevision) }
	if !signedIn || stored.Player == "" || !active() {
		return fail(portal.ErrResumeChanged.Error())
	}
	ctx, cancel := context.WithTimeout(c.ctx, 25*time.Second)
	defer cancel()
	failed := func(err error) CommunityReply {
		if !active() {
			return fail(portal.ErrResumeChanged.Error())
		}
		if unauthorized(err) {
			return CommunityReply{Error: c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.").Error}
		}
		for _, reason := range []error{portal.ErrResumeUnconfirmed, portal.ErrResumeChanged, portal.ErrResumeLimit} {
			if errors.Is(err, reason) {
				return fail(reason.Error())
			}
		}
		return fail(communityError(q.Action, err))
	}
	data := portal.CommunityData{Version: 1, Action: q.Action}
	if !writing {
		c.resumeOffers = nil
		rows, err := api.PausedSeries(ctx, stored.Token, stored.Player, q.Mode)
		if err != nil {
			return failed(err)
		}
		if !active() || ctx.Err() != nil {
			return fail(portal.ErrResumeChanged.Error())
		}
		if rows == nil {
			return fail(unavailable)
		}
		data.PausedSeries, err = c.offerResumes(stored.Player, q, rows)
		if err != nil {
			return failed(err)
		}
	} else {
		offer, exists := c.resumeOffers[q.Ref]
		if !exists || offer.revision != q.AccountRevision || offer.choice.Series.Mode != q.Mode {
			return fail(portal.ErrResumeChanged.Error())
		}
		// Consume before the first request. An uncertain response never
		// permits another write from this list, including queued clicks.
		c.resumeOffers = nil
		next, err := api.ResumeSeries(ctx, stored.Token, stored.Player, offer.choice)
		if err != nil {
			return failed(err)
		}
		if next == nil || !next.Replaces(offer.choice) || ctx.Err() != nil || !active() {
			return fail(portal.ErrResumeUnconfirmed.Error())
		}
		if _, err = c.accountHome(stored, restored); err != nil {
			return failed(errors.Join(portal.ErrResumeUnconfirmed, err))
		}
		if !active() || ctx.Err() != nil || !c.resumedCard(next.Round) {
			return fail(portal.ErrResumeUnconfirmed.Error())
		}
		data.ResumedSeries = next
	}
	c.finish(done, "")
	return CommunityReply{Data: data, Message: done}
}
