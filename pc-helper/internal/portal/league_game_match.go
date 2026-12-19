package portal

import "context"

// Only gameInfo for a participant can supply the actual deciding round.
// A public history or a record does not authorize a private match by itself.
func (s leagueGameReply) personalRound(g *LeagueGameDetail, account string) bool {
	return g != nil && g.Rated && (g.Kind == "regular" || g.Kind == "rematch") && !g.Title && !g.Cup &&
		(g.Host == account || g.Guest == account) && s.RoundID != nil && idPattern.MatchString(s.Match) &&
		(g.BestOf == 1 && s.Match == s.ID || g.BestOf == 3 && s.Match != s.ID)
}

// OwnMatch checks the confirmed result of the last round, not an aggregate
// duration or the most recent match between the two players.
func (g *LeagueGameDetail) OwnMatch(m *Match, account string) bool {
	if g == nil || !g.Personal || !g.Rated || g.Cup || g.Title || (g.Kind != "regular" && g.Kind != "rematch") ||
		len(g.Rounds) == 0 || m == nil || !m.linkedSource() || m.Self() != account || m.Host != g.Host ||
		m.Opponent != g.Guest || m.Mode != g.Mode || m.Actions == nil || len(m.Actions) != 0 ||
		m.Seconds == nil || *m.Seconds < 0 || *m.Seconds > 86400 {
		return false
	}
	last := g.Rounds[len(g.Rounds)-1]
	return last == "host" && *m.Winner == "android" || last == "guest" && *m.Winner == "pc" || last == "draw" && *m.Winner == "draw"
}

// Resolve the original signed selection afresh. No round or series ID is
// accepted from the webview. No private data leaves a rejected selection.
func (c *Client) LeagueGameMatch(ctx context.Context, token, account string, r CommunityRequest) (*LeagueGameDetail, *Match, error) {
	want := CommunityRequest{Action: "league-game-match", Mode: r.Mode, AccountRevision: r.AccountRevision,
		Name: r.Name, Page: r.Page, Rivals: r.Rivals, Ref: r.Ref, Days: r.Days}
	if r != want || r.AccountRevision == 0 || !ValidGameSelection(r) || !profileName(account) || token == "" || r.Rivals && r.Name == account {
		return nil, nil, ErrLeagueGameChanged
	}
	target, err := c.resolveLeagueGame(ctx, token, account, r)
	if err != nil {
		return nil, nil, err
	}
	var series leagueGameReply
	g, err := c.loadLeagueGame(ctx, token, *target, &series)
	if err != nil {
		return nil, nil, err
	}
	if !series.personalRound(g, account) {
		return nil, nil, ErrLeagueGameChanged
	}
	g.Personal = true
	data, err := c.Community(ctx, token, CommunityRequest{Action: "match", ID: series.Match})
	if err != nil {
		return nil, nil, err
	}
	if data.TournamentID != "" || !g.OwnMatch(data.Match, account) || data.Match.ID != series.Match {
		return nil, nil, ErrLeagueGameChanged
	}
	return g, data.Match, nil
}
