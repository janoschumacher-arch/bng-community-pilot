package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// CupSeries requires the private match ID in the bracket, not the series
// ID, a pairing number or a player's name. Draws can change this ID too.
func (c *Client) CupSeries(ctx context.Context, token string, m Match, cup string) (*SeriesView, error) {
	if token == "" || strings.ContainsAny(token, " \t\r\n") || !m.Tournament || !idPattern.MatchString(cup) ||
		!idPattern.MatchString(m.ID) || (m.Mode != "bng" && m.Mode != "roper") || m.Self() == "" ||
		!profileName(m.Host) || !profileName(m.Opponent) || strings.EqualFold(m.Host, m.Opponent) {
		return nil, c.protocol("ungültige Turnierabfrage")
	}
	switch m.State {
	case "reserved", StatePaired, StateReported:
		list, err := c.openRoundSeries(ctx, token, m.Mode)
		if err != nil {
			return nil, err
		}
		for _, row := range list {
			if row.MatchID != m.ID {
				continue
			}
			var tournament string
			if row.Kind != "cup" || json.Unmarshal(row.tournament, &tournament) != nil || tournament != cup {
				return nil, c.protocol("die Runde gehört nicht zum gewählten Turnier")
			}
			return &row.SeriesView, nil
		}
		return nil, nil
	case "confirmed":
		if m.Winner != nil {
			return c.finishedCupSeries(ctx, token, m, cup)
		}
	}
	return nil, c.protocol("die Turnierpartie hat keinen prüfbaren Stand")
}

// The last round's UUID need not be the series ID accepted by /game.
// The signed-in profile is a directory only. Never infer a series from a
// score or opponent. The private game reply must prove the exact last ID.
func (c *Client) finishedCupSeries(ctx context.Context, token string, m Match, cup string) (*SeriesView, error) {
	other := m.Host
	if m.Role == RoleHost {
		other = m.Opponent
	}
	q := url.Values{"mode": {m.Mode}}
	var self int64
	// Home contains the latest 30 matches, profile pages hold 20 series.
	for page := 0; page < 2; page++ {
		if page > 0 {
			q.Set("page", strconv.Itoa(page))
		}
		var profile leagueProfileReply
		if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/profile", q, token, nil, &profile); err != nil {
			return nil, seriesReadError(err)
		}
		history, valid := profile.checkedHistory(m.Self(), profile.Player.ID, page)
		if !valid || profile.Mode != m.Mode || profile.Player.Name != m.Self() ||
			profile.Player.ID < 1 || profile.Player.ID >= 1<<53 || page > 0 && profile.Player.ID != self ||
			len(profile.Private) == 0 || profile.Private[0] != '{' {
			return nil, c.protocol("das Turnierergebnis gehört zu einer anderen Anmeldung")
		}
		self = profile.Player.ID
		var selected *leagueGameTarget
		for i, entry := range profile.History.Entries {
			var id string
			if entry.Name != other || json.Unmarshal(entry.Cup, &id) != nil || id != cup {
				continue
			}
			if selected != nil || entry.Rounds == nil {
				return nil, c.protocol("mehrdeutige Turnierserie")
			}
			selected = &leagueGameTarget{id: entry.ID, mode: m.Mode, player: self, source: "profile",
				players: map[int64]string{self: m.Self(), entry.Rival: other},
				profile: &history.Entries[i], profileRounds: entry.Rounds, profileCup: entry.Cup}
		}
		if selected != nil {
			return c.verifyCupFinish(ctx, token, m, *selected)
		}
		if !history.More {
			break
		}
	}
	return nil, nil
}

func (c *Client) verifyCupFinish(ctx context.Context, token string, m Match, target leagueGameTarget) (*SeriesView, error) {
	var game leagueGameReply
	q := url.Values{"mode": {m.Mode}, "id": {target.id}}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/game", q, token, nil, &game); err != nil {
		return nil, seriesReadError(err)
	}
	detail := game.detail(target)
	if detail == nil || !detail.Cup || detail.Host != m.Host || detail.Guest != m.Opponent ||
		json.Unmarshal(game.RoundID, &game.Match) != nil || game.Match != m.ID || len(detail.Rounds) == 0 {
		return nil, c.protocol("der Turnierabschluss passt nicht zur letzten Runde")
	}
	last := detail.Rounds[len(detail.Rounds)-1]
	if last == "host" && *m.Winner != "android" || last == "guest" && *m.Winner != "pc" ||
		last == "draw" && *m.Winner != "draw" {
		return nil, c.protocol("die Sieger der letzten Turnierrunde stimmen nicht überein")
	}
	return game.view(), nil
}
