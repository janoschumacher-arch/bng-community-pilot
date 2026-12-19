package clientapp

import (
	"context"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

type leagueMatchReader interface {
	LeagueGameMatch(context.Context, string, string, portal.CommunityRequest) (*portal.LeagueGameDetail, *portal.Match, error)
}

type titleResultReader interface {
	LeagueTitleResult(ctx context.Context, token, account, mode, ref string) (*portal.LeagueTitleResult, error)
}

type leagueRivalsReader interface {
	LeagueRivals(ctx context.Context, token, account, name, mode string, page int) (*portal.LeagueProfile, error)
}

type leagueReader interface {
	LeagueGame(ctx context.Context, token, account string, r portal.CommunityRequest) (*portal.LeagueGameDetail, error)
	LeaguePersonal(ctx context.Context, token, account, mode string) (*portal.LeaguePersonal, error)
	LeagueRecords(context.Context, string, string, int) (*portal.LeagueRecords, error)
	LeagueTable(context.Context, string, string) (*portal.LeagueTable, error)
	LeagueProfile(ctx context.Context, token, account, name, mode string, page int) (*portal.LeagueProfile, error)
}

// The browser selects a mode, public profile and page or period. Resolve the current
// account after acquiring the command lock. No request identifier, session
// number or arbitrary payload goes to the generic Community endpoint.
func (c *Controller) readLeague(r portal.CommunityRequest) CommunityReply {
	api, ok := c.portal.(leagueReader)
	want := portal.CommunityRequest{Action: r.Action, AccountRevision: r.AccountRevision, Mode: r.Mode}
	switch r.Action {
	case "league-title-result":
		if !portal.ValidTitleRef(r.Ref) {
			return CommunityReply{Error: "Die Titelpartie ist nicht verfügbar."}
		}
		want.Ref = r.Ref
	case "league-game", "league-game-match":
		if !portal.ValidGameSelection(r) {
			return CommunityReply{Error: "Diese Ligapartie ist nicht verfügbar."}
		}
		want.Name, want.Page, want.Days, want.Ref, want.Rivals = r.Name, r.Page, r.Days, r.Ref, r.Rivals
	case "league-records":
		if !portal.ValidRecordPeriod(r.Days) {
			return CommunityReply{Error: "Dieser Zeitraum ist nicht verfügbar."}
		}
		want.Days = r.Days
	case "league-profile":
		want.Name = r.Name
		want.Page, want.Rivals = r.Page, r.Rivals
	}
	if !ok || r != want || r.AccountRevision == 0 || (r.Mode != "bng" && r.Mode != "roper") ||
		r.Page < 0 || r.Page > 1000000 || r.Action == "league-profile" && !inviteName.MatchString(r.Name) {
		return CommunityReply{Error: "Diese Ligaansicht ist nicht verfügbar."}
	}
	if !c.beginAction("Ligastand wird geladen …") {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(message string) CommunityReply {
		c.finish("Ligastand nicht geladen.", message)
		return CommunityReply{Error: message}
	}
	stored, _, ok := c.session()
	const changed = "Prüfe deine Anmeldung, bevor du die Ligaansicht öffnest."
	if !ok || stored.Player == "" || !c.activeAccountRevision(stored, r.AccountRevision) {
		return fail(changed)
	}
	if r.Rivals && (r.Name == "" || r.Name == stored.Player) {
		return fail("Diese Ligaansicht ist nicht verfügbar.")
	}
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	data := portal.CommunityData{Version: 1, Action: r.Action}
	var err error
	switch r.Action {
	case "league-title-result":
		reader, available := api.(titleResultReader)
		if !available {
			return fail("Dieses Portal bietet keine Titelpartie an.")
		}
		data.LeagueTitleResult, err = reader.LeagueTitleResult(ctx, stored.Token, stored.Player, r.Mode, r.Ref)
		if v := data.LeagueTitleResult; err == nil && v != nil && !validTitleResult(v, r, stored.Player) {
			return fail("Die Titelpartie passt nicht mehr zum aktuellen Stand. Lade „Meine Liga“ neu.")
		}
	case "league-game-match":
		reader, available := api.(leagueMatchReader)
		if !available {
			return fail("Diese Ligapartie ist nicht verfügbar.")
		}
		data.LeagueGame, data.Match, err = reader.LeagueGameMatch(ctx, stored.Token, stored.Player, r)
		if err == nil && (data.LeagueGame == nil || !matchesLeagueSelection(data.LeagueGame, r) ||
			!data.LeagueGame.OwnMatch(data.Match, stored.Player)) {
			return fail(portal.ErrLeagueGameChanged.Error())
		}
	case "league-game":
		data.LeagueGame, err = api.LeagueGame(ctx, stored.Token, stored.Player, r)
		if v := data.LeagueGame; err == nil && v != nil && !matchesLeagueSelection(v, r) {
			return fail(changed)
		}
	case "league-records":
		data.LeagueRecords, err = api.LeagueRecords(ctx, stored.Token, r.Mode, r.Days)
	case "league-personal":
		data.LeaguePersonal, err = api.LeaguePersonal(ctx, stored.Token, stored.Player, r.Mode)
		if v := data.LeaguePersonal; err == nil && v != nil && (v.Name != stored.Player || v.Mode != r.Mode) {
			return fail(changed)
		}
	case "league-table":
		data.LeagueTable, err = api.LeagueTable(ctx, stored.Token, r.Mode)
	case "league-profile":
		if r.Rivals {
			reader, available := api.(leagueRivalsReader)
			if !available {
				return fail("Diese Ligaansicht ist nicht verfügbar.")
			}
			data.LeagueProfile, err = reader.LeagueRivals(ctx, stored.Token, stored.Player, r.Name, r.Mode, r.Page)
		} else {
			data.LeagueProfile, err = api.LeagueProfile(ctx, stored.Token, stored.Player, r.Name, r.Mode, r.Page)
		}
		if v := data.LeagueProfile; err == nil && v != nil && (v.Name != r.Name || v.Mode != r.Mode ||
			v.History.Page != r.Page || v.Rivals != r.Rivals || r.Rivals && v.Comparison == nil) {
			return fail(changed)
		}
	}
	if !c.activeAccountRevision(stored, r.AccountRevision) {
		return fail(changed)
	}
	if unauthorized(err) {
		s := c.finishExpired("Die Portalsitzung ist abgelaufen. Bitte melde dich erneut an.")
		return CommunityReply{Error: s.Error}
	}
	if err != nil {
		return fail(communityError(r.Action, err))
	}
	if ctx.Err() != nil {
		return fail("Die Ligaabfrage hat zu lange gedauert. Bitte erneut versuchen.")
	}
	if data.LeagueTitleResult == nil && data.LeagueGame == nil && data.LeagueProfile == nil && data.LeagueTable == nil && data.LeagueRecords == nil && data.LeaguePersonal == nil {
		return fail("Dieses Portal bietet keine Ligaansicht an.")
	}
	data.LeaguePersonal = c.offerTitleChoices(data.LeaguePersonal, r.AccountRevision)
	c.rememberGuestRef(stored, data.Match)
	c.finish("Ligastand aktualisiert.", "")
	return CommunityReply{Data: data}
}

// Only a verified profile post can lead to a game outside the requested
// mode. Its owner must still be one of the two players. Records, history
// and title results retain their original, single-mode contract.
func matchesLeagueSelection(g *portal.LeagueGameDetail, r portal.CommunityRequest) bool {
	if g.Ref != r.Ref {
		return false
	}
	if !g.PostLink {
		return g.Mode == r.Mode
	}
	return r.Name != "" && r.Days == 0 && (g.Mode == "bng" || g.Mode == "roper") &&
		(g.Host == r.Name && validTitleOpponent(r.Name, g.Guest) ||
			g.Guest == r.Name && validTitleOpponent(r.Name, g.Host))
}

// A title decision is never a public match link. Validate the result from
// either perspective before sending it to the window that requested it.
func validTitleResult(r *portal.LeagueTitleResult, q portal.CommunityRequest, account string) bool {
	g := r.Game
	if g.PostLink || g.Ref != q.Ref || g.Mode != q.Mode || !g.Title || !g.Rated || g.BestOf != 3 ||
		!(g.Kind == "title" && !g.Cup || g.Kind == "cup" && g.Cup) ||
		!(g.Host == account && validTitleOpponent(account, g.Guest) || g.Guest == account && validTitleOpponent(account, g.Host)) ||
		r.Since < 1 || g.At > 8640000000000000 || r.Since > g.At || r.Defense != (r.Since < g.At) ||
		g.Seconds < 0 || g.Seconds > 86400*int64(len(g.Rounds)) {
		return false
	}
	host, guest, draws := 0, 0, 0
	for _, round := range g.Rounds {
		if host >= 2 || guest >= 2 {
			return false
		}
		switch round {
		case "host":
			host++
		case "guest":
			guest++
		case "draw":
			draws++
		default:
			return false
		}
	}
	return host == g.HostWins && guest == g.GuestWins && draws == g.Draws &&
		(host == 2 && g.Host == r.Champion || guest == 2 && g.Guest == r.Champion)
}
