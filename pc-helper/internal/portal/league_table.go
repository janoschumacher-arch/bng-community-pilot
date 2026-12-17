package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// LeagueTable exports only display data. An empty Champion means that first
// place is vacant, even if other players already have ranks.
type LeagueTable struct {
	Mode      string          `json:"mode"`
	Champion  string          `json:"champion"`
	Threshold LeagueThreshold `json:"threshold"`
	Players   []LeaguePlayer  `json:"players"`
	byName    map[string]int64
}

// The profile lookup may use only an exact name from this authenticated
// snapshot. IDs must never cross the desktop bridge.
func (table *LeagueTable) playerID(name string) int64 {
	if table == nil {
		return 0
	}
	return table.byName[name]
}

// Players counts active players now, Monthly at the start of the Berlin
// calendar month. Neither activity nor rank grants permission to play.
type LeagueThreshold struct {
	Players   int `json:"players"`
	Monthly   int `json:"monthly"`
	Games     int `json:"games"`
	Opponents int `json:"opponents"`
}

type LeaguePlayer struct {
	Name      string `json:"name"`
	Rank      int    `json:"rank"` // zero for a player without an active rank
	Elo       int    `json:"elo"`
	Wins      int    `json:"wins"`
	Draws     int    `json:"draws"`
	Losses    int    `json:"losses"`
	Level     string `json:"level"`
	Activity  int    `json:"activity"`
	Opponents int    `json:"opponents"`
}

// The authenticated route always includes champion and rank, explicitly
// null when vacant. A missing field is not the legacy public ladder.
type leagueTableReply struct {
	Mode      string
	Champion  json.RawMessage
	Threshold leagueThresholdReply
	Players   []leaguePlayerReply
}

type leagueThresholdReply struct {
	Players, Monthly, Games, Opponents *int
}

type leaguePlayerReply struct {
	ID                       int64
	Name                     string
	Rank                     json.RawMessage
	Elo, Wins, Draws, Losses *int
	Level                    string
	Activity, Opponents      *int
}

func leagueCounts(values ...*int) bool {
	for _, n := range values {
		if n == nil || *n < 0 || int64(*n) >= 1<<53 {
			return false
		}
	}
	return true
}

func (p leaguePlayerReply) player() (LeaguePlayer, bool) {
	var rank int
	if p.ID <= 0 || p.ID >= 1<<53 || !linkedName.MatchString(p.Name) || strings.Trim(p.Name, ".") == "" ||
		string(p.Rank) != "null" && (json.Unmarshal(p.Rank, &rank) != nil || rank <= 0 || int64(rank) >= 1<<53) ||
		p.Elo == nil || int64(*p.Elo) <= -(1<<53) || int64(*p.Elo) >= 1<<53 ||
		!leagueCounts(p.Wins, p.Draws, p.Losses, p.Activity, p.Opponents) {
		return LeaguePlayer{}, false
	}
	switch p.Level {
	case "Inaktiv", "Selten aktiv", "Gelegentlich aktiv", "Aktiv", "Sehr aktiv":
	default:
		return LeaguePlayer{}, false
	}
	games := int64(*p.Wins) + int64(*p.Draws) + int64(*p.Losses)
	if games == 0 || games >= 1<<53 || int64(*p.Activity) > games || *p.Opponents > *p.Activity ||
		(*p.Activity == 0) != (*p.Opponents == 0) || (*p.Activity == 0) != (p.Level == "Inaktiv") {
		return LeaguePlayer{}, false
	}
	return LeaguePlayer{
		Name: p.Name, Rank: rank, Elo: *p.Elo, Wins: *p.Wins, Draws: *p.Draws, Losses: *p.Losses,
		Level: p.Level, Activity: *p.Activity, Opponents: *p.Opponents,
	}, true
}

// LeagueTable reads one authenticated Open Ladder snapshot for one mode.
func (c *Client) LeagueTable(ctx context.Context, token, mode string) (*LeagueTable, error) {
	if token == "" || strings.ContainsAny(token, " \t\r\n") || (mode != "bng" && mode != "roper") {
		return nil, c.protocol("ungültige Anfrage zur Ligatabelle")
	}
	var reply leagueTableReply
	q := url.Values{"mode": {mode}}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/ladder", q, token, nil, &reply); err != nil {
		return nil, err
	}
	var champion int64
	t := reply.Threshold
	if reply.Mode != mode || reply.Players == nil ||
		string(reply.Champion) != "null" && (json.Unmarshal(reply.Champion, &champion) != nil || champion <= 0 || champion >= 1<<53) ||
		!leagueCounts(t.Players, t.Monthly, t.Games, t.Opponents) ||
		*t.Games == 0 || *t.Opponents == 0 || *t.Monthly > len(reply.Players) {
		return nil, c.protocol("unvollständige Ligatabelle")
	}
	table := &LeagueTable{
		Mode: mode, Players: make([]LeaguePlayer, 0, len(reply.Players)),
		Threshold: LeagueThreshold{Players: *t.Players, Monthly: *t.Monthly, Games: *t.Games, Opponents: *t.Opponents},
		byName:    make(map[string]int64, len(reply.Players)),
	}
	ids := make(map[int64]bool)
	names := make(map[string]bool)
	active := 0
	for i, row := range reply.Players {
		p, ok := row.player()
		key := strings.ToLower(p.Name)
		if !ok || ids[row.ID] || names[key] || (p.Rank == 1) != (row.ID == champion) ||
			i > 0 && p.Rank > 0 && (table.Players[i-1].Rank == 0 || table.Players[i-1].Rank >= p.Rank) {
			return nil, c.protocol("ungültige Platzierung in der Ligatabelle")
		}
		ids[row.ID], names[key] = true, true
		table.byName[p.Name] = row.ID
		if row.ID == champion {
			table.Champion = p.Name
		}
		if p.Activity > 0 {
			active++
		}
		table.Players = append(table.Players, p)
	}
	if champion != 0 && table.Champion == "" || active != *t.Players {
		return nil, c.protocol("Titel oder Aktivität der Ligatabelle ist widersprüchlich")
	}
	return table, nil
}
