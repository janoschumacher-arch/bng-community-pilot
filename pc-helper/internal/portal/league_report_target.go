package portal

import (
	"context"
	"net/http"
	"net/url"
)

// TargetsReport is a read. Saving still needs a separate, current selection
// from the owner's private contributions, never a series ID or a public link.
func (r CommunityRequest) TargetsReport() bool {
	return r.Action == "league-game-report" || r.Action == "league-round-report"
}

func (r CommunityRequest) selectedGameField(key string) bool {
	link := r.Action == "league-game-report" || r.Action == "league-game-match"
	switch key {
	case "action", "mode", "accountRevision":
		return true
	case "id":
		return r.Action == "league-round-report"
	case "ref":
		return link
	case "name", "page", "rivals":
		return link && r.Name != ""
	case "days":
		return link && r.Name == ""
	}
	return false
}

type reportGame struct {
	series leagueGameReply
	source *LeagueGameDetail
}

// Reconcile the same series with the owner's perspective, including the
// exact order of draws, the cup and both players. Public links may originate
// on the opponent's page, in the record book or in the other league.
func (g *reportGame) matches(owner leagueGameTarget) bool {
	d := g.series.detail(owner)
	return d != nil && (g.source == nil || g.source.Host == d.Host && g.source.Guest == d.Guest)
}

func (c *Client) readGameReport(ctx context.Context, token, account string, r CommunityRequest) (*LeaguePosts, error) {
	var game reportGame
	s := &game.series
	if r.Action == "league-game-report" {
		target, err := c.resolveLeagueGame(ctx, token, account, r)
		if err != nil {
			return nil, err
		}
		if target.profile != nil && len(target.profileRounds) == 0 {
			return nil, ErrLeagueGameChanged
		}
		game.source, err = c.loadLeagueGame(ctx, token, *target, s)
		if err != nil {
			return nil, err
		}
		if game.source.Host != account && game.source.Guest != account {
			return nil, ErrLeagueGameChanged
		}
	} else {
		// A private series view supplies its series ID, not a later round's
		// ID. The owner and opponent are bound below by the private history.
		if err := c.queryLeagueGame(ctx, token, r.Mode, r.ID, s); err != nil {
			return nil, err
		}
		if s.checkedResult(leagueGameTarget{id: r.ID, mode: r.Mode, player: s.Android}) == nil {
			return nil, ErrLeagueGameChanged
		}
	}
	// gameInfo withholds the current round from spectators. Its syntax was
	// checked above. Never infer participation from a public result alone.
	if s.RoundID == nil {
		return nil, ErrLeagueGameChanged
	}
	q := url.Values{"mode": {s.Mode}, "tab": {"matches"}, "reportGame": {s.ID}}
	var p leagueProfileReply
	if err := c.callQuery(ctx, http.MethodGet, editorPath, q, token, nil, &p); err != nil {
		return nil, err
	}
	if p.History.Page == nil || *p.History.Page < 0 || *p.History.Page > 1000000 {
		return nil, ErrLeagueGameChanged
	}
	r.Page, r.Mode = *p.History.Page, s.Mode
	current := p.managedPosts(token, account, r, &game)
	// Older portals may ignore reportGame. Never scan the history or fall
	// back to the first game, even if opponent, time and score all match.
	if current == nil || current.view.TargetIndex == nil {
		return nil, ErrLeagueGameChanged
	}
	return &current.view, nil
}
