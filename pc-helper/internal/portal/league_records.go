package portal

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
)

// These are the pilot settings from league/core.cjs. The current records
// endpoint omits both thresholds and mode. Reject conflicting metadata if
// a later server includes it instead of silently applying the wrong rules.
const (
	recordMinEloGames  = 10
	recordMinRateGames = 20
)

// LeagueRecords contains only the displayed record book for one mode.
// Player and series IDs are local to the two authenticated reads.
type LeagueRecords struct {
	Mode         string              `json:"mode"`
	Days         int                 `json:"days"`
	MinEloGames  int                 `json:"minEloGames"`
	MinRateGames int                 `json:"minRateGames"`
	Streaks      []LeagueRecordEntry `json:"streaks"`
	Elo          []LeagueRecordEntry `json:"elo"`
	Rates        []LeagueRecordEntry `json:"rates"`
	Reigns       []LeagueReign       `json:"reigns"`
}

type LeagueRecordEntry struct {
	Ref   string `json:"ref,omitempty"`
	Name  string `json:"name"`
	Games int    `json:"games"`
	Wins  int    `json:"wins"`
	Value int    `json:"value"` // wins in a row, peak Elo or rounded percentage
}

type LeagueReign struct {
	Ref      string `json:"ref,omitempty"`
	Name     string `json:"name"`
	Start    int64  `json:"start"` // UTC milliseconds
	End      int64  `json:"end"`   // zero for the current champion
	Defenses int    `json:"defenses"`
}

type leagueRecordsReply struct {
	Days                            *int
	Mode, MinEloGames, MinRateGames json.RawMessage
	Rows                            []leagueRecordRow
	Reigns                          []leagueReignReply
}

type leagueRecordRow struct {
	ID                                       int64
	Mode, Name                               json.RawMessage
	Games, Wins, Streak, BestStreak, BestElo *int
	Run, Peak, Last                          string
}

type leagueReignReply struct {
	Player          int64
	ID              string
	Mode, Name, End json.RawMessage
	Start           int64
	Defenses        *int
}

func optionalRecordField[T comparable](raw json.RawMessage, expected T) bool {
	if raw == nil {
		return true
	}
	var value *T
	return json.Unmarshal(raw, &value) == nil && value != nil && *value == expected
}

// ValidRecordPeriod accepts only the four periods offered by Open Ladder.
func ValidRecordPeriod(days int) bool {
	return days == 0 || days == 28 || days == 90 || days == 365
}

// LeagueRecords resolves each ID through a fresh table for the requested
// mode. A database reset may have reassigned IDs since the previous call.
func (c *Client) LeagueRecords(ctx context.Context, token, mode string, days int) (*LeagueRecords, error) {
	return c.leagueRecords(ctx, token, mode, days, nil)
}

func (c *Client) leagueRecords(ctx context.Context, token, mode string, days int, pick *gameSelection) (*LeagueRecords, error) {
	if !ValidRecordPeriod(days) {
		return nil, c.protocol("ungültiger Zeitraum für das Rekordbuch")
	}
	table, err := c.LeagueTable(ctx, token, mode)
	if err != nil {
		return nil, err
	}
	var reply leagueRecordsReply
	q := url.Values{"mode": {mode}, "days": {strconv.Itoa(days)}}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/records", q, token, nil, &reply); err != nil {
		return nil, err
	}
	book, ok := reply.view(table, days)
	if !ok {
		return nil, c.protocol("das Rekordbuch ist unvollständig oder widerspricht der Ligatabelle")
	}
	reply.linkGames(token, table, book, pick)
	return book, nil
}

type leagueRecordCandidate struct {
	entry LeagueRecordEntry
	id    int64
	key   float64
}

// league/competition.cjs sorts by the unrounded value, then numeric ID.
// Equal percentages on screen can therefore still have different ranks.
func bestRecords(list []leagueRecordCandidate) []LeagueRecordEntry {
	slices.SortFunc(list, func(a, b leagueRecordCandidate) int {
		if order := cmp.Compare(b.key, a.key); order != 0 {
			return order
		}
		return cmp.Compare(a.id, b.id)
	})
	top := make([]LeagueRecordEntry, min(len(list), 10))
	for i := range top {
		top[i] = list[i].entry
	}
	return top
}

func (r leagueRecordRow) valid(p LeaguePlayer, mode string, days int) bool {
	if !optionalRecordField(r.Mode, mode) || !optionalRecordField(r.Name, p.Name) ||
		!leagueCounts(r.Games, r.Wins, r.Streak, r.BestStreak) || *r.Games == 0 ||
		*r.Wins > *r.Games || *r.Streak > *r.BestStreak || *r.BestStreak > *r.Wins ||
		(*r.Wins > 0) != (*r.BestStreak > 0) ||
		*r.Wins == 0 && r.Run != "" || *r.Wins > 0 && !idPattern.MatchString(r.Run) ||
		!idPattern.MatchString(r.Peak) || !idPattern.MatchString(r.Last) ||
		r.BestElo == nil || *r.BestElo < p.Elo || int64(*r.BestElo) >= 1<<53 {
		return false
	}
	// The latest rated game is included in any nonempty period for this
	// player. All-time wins and games must match the table exactly.
	other := int64(*r.Games - *r.Wins)
	totalOther := int64(p.Losses) + int64(p.Draws)
	if days == 0 {
		return *r.Wins == p.Wins && other == totalOther
	}
	return *r.Wins <= p.Wins && other <= totalOther
}

func (r leagueRecordsReply) view(table *LeagueTable, days int) (*LeagueRecords, bool) {
	if r.Days == nil || *r.Days != days || !optionalRecordField(r.Mode, table.Mode) ||
		!optionalRecordField(r.MinEloGames, recordMinEloGames) || !optionalRecordField(r.MinRateGames, recordMinRateGames) ||
		r.Rows == nil || r.Reigns == nil || days == 0 && len(r.Rows) != len(table.Players) {
		return nil, false
	}
	players := make(map[int64]LeaguePlayer, len(table.Players))
	for _, p := range table.Players {
		players[table.playerID(p.Name)] = p
	}
	var streaks, elo, rates []leagueRecordCandidate
	seen := make(map[int64]bool, len(r.Rows))
	for _, row := range r.Rows {
		p, ok := players[row.ID]
		if !ok || seen[row.ID] || !row.valid(p, table.Mode, days) {
			return nil, false
		}
		seen[row.ID] = true
		games, wins := *row.Games, *row.Wins
		candidate := func(value int, key float64) leagueRecordCandidate {
			entry := LeagueRecordEntry{Name: p.Name, Games: games, Wins: wins, Value: value}
			return leagueRecordCandidate{entry: entry, id: row.ID, key: key}
		}
		if *row.BestStreak > 0 {
			streaks = append(streaks, candidate(*row.BestStreak, float64(*row.BestStreak)))
		}
		if games >= recordMinEloGames {
			elo = append(elo, candidate(*row.BestElo, float64(*row.BestElo)))
		}
		if games >= recordMinRateGames {
			rate := float64(wins) / float64(games)
			rates = append(rates, candidate(int(math.Round(rate*100)), rate))
		}
	}
	reigns, ok := r.reigns(players, table.Mode, table.Champion)
	if !ok {
		return nil, false
	}
	return &LeagueRecords{
		Mode: table.Mode, Days: days, MinEloGames: recordMinEloGames, MinRateGames: recordMinRateGames,
		Streaks: bestRecords(streaks), Elo: bestRecords(elo), Rates: bestRecords(rates), Reigns: reigns,
	}, true
}

// A reign can start before the requested period, even when no game was
// played in it. The portal shows every overlapping reign, newest first.
func (r leagueRecordsReply) reigns(players map[int64]LeaguePlayer, mode, champion string) ([]LeagueReign, bool) {
	const maxDate = 8640000000000000 // JavaScript Date limit, in milliseconds
	out := make([]LeagueReign, 0, len(r.Reigns))
	seen := make(map[string]bool, len(r.Reigns))
	var previousEnd int64
	var current string
	for _, item := range r.Reigns {
		p, ok := players[item.Player]
		if !ok || !optionalRecordField(item.Mode, mode) || !optionalRecordField(item.Name, p.Name) ||
			!idPattern.MatchString(item.ID) || seen[item.ID] || !leagueCounts(item.Defenses) || *item.Defenses >= p.Wins ||
			item.Start < 1 || item.Start > maxDate || item.Start < previousEnd || current != "" {
			return nil, false
		}
		seen[item.ID] = true
		var end int64
		if string(item.End) == "null" {
			current = p.Name
		} else if json.Unmarshal(item.End, &end) != nil || end < item.Start || end > maxDate {
			return nil, false
		}
		out = append(out, LeagueReign{Name: p.Name, Start: item.Start, End: end, Defenses: *item.Defenses})
		previousEnd = end
	}
	slices.Reverse(out)
	return out, current == champion
}
