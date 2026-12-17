package portal

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// LeagueTitleResult is a completed title game between this account and the
// current champion, or a win of this account as the current champion.
// The game and the title history must independently confirm the winner.
type LeagueTitleResult struct {
	Game     LeagueGameDetail `json:"game"`
	Champion string           `json:"champion"`
	Since    int64            `json:"since"`
	Defense  bool             `json:"defense"`
}

type titleResultSelection struct {
	target  leagueGameTarget
	winner  int64
	since   int64
	defense bool
}

// The authenticated profile already contains a page in confirmation order.
// Do not look up any opponent or fetch extra pages when opening Meine Liga.
// Never substitute an older decisive match for a more recent doubtful one.
func (p personalTitleReply) linkResult(s *personalSnapshot, token string) {
	t := &s.view.Title
	holder, ok := personalNumber(p.Champion)
	me := s.profile.Player
	if !ok || holder == 0 || !idPattern.MatchString(p.Race) || t.UnderReview ||
		(t.Phase != "idle" && t.Phase != "priority") || !p.titleRoles(me.ID, holder, t) || t.Participant ||
		t.Appointment != nil || t.IsReserved || t.Alternate || t.Qualifying {
		return
	}
	var profile leagueProfileReply
	profile.Player.ID, profile.Player.Name = me.ID, me.Name
	if json.Unmarshal(s.profile.History, &profile.History) != nil {
		return
	}
	history, ok := profile.checkedHistory(me.Name, 0, 0)
	if !ok {
		return
	}
	for i, entry := range history.Entries {
		if !entry.Title {
			continue
		}
		g := profile.History.Entries[i]
		if !entry.Rated || g.ID == p.Race {
			return
		}
		winner, valid := titleWinner(g.Rounds, entry, me.ID, g.Rival)
		if !valid || winner != holder {
			return
		}
		target := leagueGameTarget{id: g.ID, mode: p.Mode, player: me.ID, source: "profile", profile: &entry,
			players: map[int64]string{me.ID: me.Name, g.Rival: g.Name}, profileRounds: g.Rounds, profileCup: g.Cup}
		pick := &titleResultSelection{target: target, winner: winner}
		if winner == me.ID && !pick.linkReign(s.profile.Reigns) {
			return
		}
		// A title result must not accept a link from a public profile, even
		// if that profile belongs to the same user and contains this game.
		pick.target.ref = target.reference(token, 0, g.Rival, []any{"personal-title/v1", p.Race, holder, me.Name, entry})
		if !ValidTitleRef(pick.target.ref) {
			return
		}
		s.result = pick
		t.ResultRef = pick.target.ref
		return
	}
}

// Check the history before offering an action. Draws can extend a series,
// but the deciding win must be the last entry and the score is personal.
func titleWinner(rounds []*int64, g LeagueGame, me, rival int64) (int64, bool) {
	wins, losses := 0, 0
	for _, id := range rounds {
		if wins == 2 || losses == 2 {
			return 0, false
		}
		switch {
		case id == nil:
		case *id == me:
			wins++
		case *id == rival:
			losses++
		default:
			return 0, false
		}
	}
	if g.Score != strconv.Itoa(wins)+":"+strconv.Itoa(losses) {
		return 0, false
	}
	if wins == 2 && g.Result == "S" {
		return me, true
	}
	return rival, losses == 2 && g.Result == "N"
}

// The first series that awarded the current reign is identified by its
// own ID. A later defense does not create another reign or change its start.
func (p *titleResultSelection) linkReign(raw json.RawMessage) bool {
	var history []leagueReignReply
	if json.Unmarshal(raw, &history) != nil || len(history) == 0 {
		return false
	}
	seen := make(map[string]bool, len(history))
	var end int64
	for i, r := range history {
		if r.Player != 0 && r.Player != p.winner || !optionalRecordField(r.Mode, p.target.mode) ||
			!optionalRecordField(r.Name, p.target.players[p.winner]) ||
			!idPattern.MatchString(r.ID) || seen[r.ID] || r.Start < 1 || r.Start < end || r.Start > 8640000000000000 ||
			!leagueCounts(r.Defenses) {
			return false
		}
		seen[r.ID] = true
		if i < len(history)-1 {
			if r.ID == p.target.id || json.Unmarshal(r.End, &end) != nil || string(r.End) == "null" ||
				end < r.Start || end > 8640000000000000 {
				return false
			}
			continue
		}
		if string(r.End) != "null" {
			return false
		}
		p.since, p.defense = r.Start, r.ID != p.target.id
		if p.defense {
			return *r.Defenses > 0 && r.Start < p.target.profile.At
		}
		return r.Start == p.target.profile.At
	}
	return false
}

func (c *Client) LeagueTitleResult(ctx context.Context, token, account, mode, ref string) (*LeagueTitleResult, error) {
	if !ValidTitleRef(ref) {
		return nil, ErrLeagueGameChanged
	}
	s, err := c.readPersonal(ctx, token, account, mode)
	if err != nil {
		return nil, err
	}
	pick := s.result
	if pick == nil || !hmac.Equal([]byte(pick.target.ref), []byte(ref)) {
		return nil, ErrLeagueGameChanged
	}
	name := pick.target.players[pick.winner]
	if pick.winner != pick.target.player {
		// Only the winner can supply the history of the current reign.
		var rival struct {
			profileIdentity
			Champion   *bool
			Comparison struct{ Rival int64 }
			Stats      struct{ Rank int64 }
			Reigns     json.RawMessage
		}
		q := url.Values{"mode": {mode}, "id": {strconv.FormatInt(pick.winner, 10)}}
		if err = c.callQuery(ctx, http.MethodGet, "/api/client/league/profile", q, token, nil, &rival); err != nil {
			return nil, err
		}
		if !rival.matches(mode, name) || rival.Player.ID != pick.winner || rival.Comparison.Rival != pick.target.player ||
			rival.Champion == nil || !*rival.Champion || rival.Stats.Rank != 1 || !pick.linkReign(rival.Reigns) {
			return nil, ErrLeagueGameChanged
		}
	}
	game, err := c.readLeagueGame(ctx, token, pick.target)
	if err != nil {
		return nil, err
	}
	if game == nil || !game.Title || !game.Rated || game.BestOf != 3 || game.Kind != "title" && game.Kind != "cup" {
		return nil, ErrLeagueGameChanged
	}
	// A review or a new assignment can begin during the other reads.
	var after personalTitleReply
	if err = c.callQuery(ctx, http.MethodGet, "/api/client/league/title", url.Values{"mode": {mode}}, token, nil, &after); err != nil {
		return nil, err
	}
	title, ok := after.view(s.profile, s.rank)
	if !ok || title.ProtectedUntil != s.view.Title.ProtectedUntil || title.DefenseDue != s.view.Title.DefenseDue {
		return nil, ErrLeagueGameChanged
	}
	check := &personalSnapshot{profile: s.profile, view: LeaguePersonal{Title: title}}
	after.linkResult(check, token)
	if !hmac.Equal([]byte(check.view.Title.ResultRef), []byte(ref)) {
		return nil, ErrLeagueGameChanged
	}
	return &LeagueTitleResult{Game: *game, Champion: name, Since: pick.since, Defense: pick.defense}, nil
}
