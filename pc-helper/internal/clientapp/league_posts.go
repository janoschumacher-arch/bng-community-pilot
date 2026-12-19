package clientapp

import (
	"context"
	"errors"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

type leaguePostsAPI interface {
	LeaguePosts(context.Context, string, string, portal.CommunityRequest) (*portal.LeaguePosts, error)
}

// An own post may be private even if a different section is public.
// Keep texts and selection references out of the snapshot and report queue.
func (c *Controller) manageLeaguePosts(r portal.CommunityRequest) CommunityReply {
	api, ok := c.portal.(leaguePostsAPI)
	const changed = "Deine Beiträge haben sich geändert. Lade sie erneut."
	const uncertain = "Die Änderung ist nicht bestätigt. Prüfe zuerst deine Beiträge."
	const expired = "Die Anmeldung hat sich geändert."
	if !ok || !portal.ValidLeaguePostsRequest(r) {
		return CommunityReply{Error: "Diese Ligaansicht ist nicht verfügbar."}
	}
	read := r.Action == "league-posts" || r.TargetsReport()
	label := "Ligastand wird geladen …"
	if !read {
		label = "Beitrag wird gespeichert …"
	}
	if !c.beginAction(label) {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(message string) CommunityReply {
		c.finish("Portalaktion nicht ausgeführt.", message)
		return CommunityReply{Error: message}
	}
	stored, _, signedIn := c.session()
	active := func() bool { return c.activeAccountRevision(stored, r.AccountRevision) }
	if !signedIn || stored.Player == "" || !active() || r.Rivals && r.Name == stored.Player {
		return fail(expired)
	}
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	defer cancel()
	view, err := api.LeaguePosts(ctx, stored.Token, stored.Player, r)
	switch {
	case !active():
		return fail(expired)
	case unauthorized(err):
		s := c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.")
		return CommunityReply{Error: s.Error}
	case errors.Is(err, portal.ErrLeaguePostsUnconfirmed):
		return fail(uncertain)
	case errors.Is(err, portal.ErrLeaguePostsChanged):
		// Only a definite rejection of this account's write may offer a
		// fresh review. Ambiguous replies must never trigger a resubmission.
		reply := fail(changed)
		reply.PostsChanged = !read
		return reply
	case err != nil:
		return fail(communityError(r.Action, err))
	}
	if ctx.Err() != nil || view == nil || view.Name != stored.Player || !matchesPostSelection(view, r) ||
		view.Entries == nil || view.Games == nil || view.Visible == nil ||
		len(view.Entries) > 116 || len(view.Games) > 20 || len(view.Visible) > 3 {
		if read {
			return fail(changed)
		}
		return fail(uncertain)
	}
	c.finish("Ligastand aktualisiert.", "")
	return CommunityReply{Data: portal.CommunityData{Version: 1, Action: r.Action, LeaguePosts: view}}
}

func matchesPostSelection(v *portal.LeaguePosts, r portal.CommunityRequest) bool {
	if !r.TargetsReport() {
		return v.TargetIndex == nil && v.Mode == r.Mode && v.Page == r.Page
	}
	if v.TargetIndex == nil || *v.TargetIndex < 0 || *v.TargetIndex >= len(v.Games) ||
		v.Page < 0 || v.Page > 1000000 || (v.Mode != "bng" && v.Mode != "roper") {
		return false
	}
	// Only a resolved profile post may point into the other league.
	return v.Mode == r.Mode || r.Action == "league-game-report" && r.Name != ""
}
