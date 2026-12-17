package w2file

import (
	"bytes"
	"math"
	"strings"
	"unicode"
)

// FreeResult is a local display value. It cannot carry a portal report.
type FreeResult struct {
	Winner      string
	WinningTeam string
	Draw        bool
	Seconds     int
	Reason      string
	Teams       []FreeTeam
}

type FreeTeam struct {
	Controller int    `json:"controller"`
	Name       string `json:"name"`
	Health     int    `json:"health"` // remaining LP, even on forfeited teams
	Forfeited  bool   `json:"forfeited"`
}

// EvaluateFreeTeams is only for free network rounds with 3–6 teams shared
// by two players. The caller checks file stability and round ownership.
func EvaluateFreeTeams(stats, game []byte, p Players) FreeResult {
	invalid := FreeResult{Reason: "Die Rundendaten sind unvollständig oder widersprüchlich."}
	if !header(game, GameBytes, "GAME") || !header(stats, StatsBytes, "STAT") {
		return invalid
	}
	if u32(stats, statsRoundStatus) != completedRound {
		return FreeResult{Reason: "Die Runde ist nicht abgeschlossen."}
	}
	count := int(game[gameTeamCount])
	seconds := u32(stats, statsSeconds)
	if count < 3 || count > maxTeams || u32(stats, statsTeamCount) != uint32(count) ||
		game[gameControllerCount] != 2 || seconds > maxSeconds {
		return invalid
	}
	for i := 0; i < maxControllers; i++ {
		flag := u32(stats, statsControllerFlags+4*i)
		if i < 2 && flag != 1 || i >= 2 && flag != 0 {
			return FreeResult{Reason: "Es müssen genau zwei Spieler aktiv sein."}
		}
	}
	players := [2]string{p.Host, p.Guest}
	local := game[gameLocalController]
	if local > 1 || p.Role != [2]Role{RoleHost, RoleGuest}[local] || strings.EqualFold(p.Host, p.Guest) {
		return FreeResult{Reason: "Die Spielerseiten lassen sich nicht eindeutig zuordnen."}
	}
	for i, name := range players {
		start := gameControllerFirst + i*gameControllerBytes
		if !equalName(freeName(game[start:start+gameNickBytes]), name) {
			return FreeResult{Reason: "Die Spielernamen passen nicht zur gestarteten Runde."}
		}
	}

	// NativeMatchResults uses the first team's worm count for standings.
	// Only accept rounds where all teams agree with that count and GAME.DAT.
	worms := u32(stats, statsTeamFirst+teamWorms)
	if worms == 0 || worms > maxWorms {
		return invalid
	}
	result := FreeResult{Seconds: int(seconds), Teams: make([]FreeTeam, 0, count)}
	var seen [2]bool
	for i := 0; i < count; i++ {
		base := gameTeamFirst + i*gameTeamBytes
		record := statsTeamFirst + i*statsTeamBytes
		owner := int(game[base])
		quit := u32(stats, record+teamForfeit)
		if owner > 1 || quit > 1 || game[base+262] != byte(worms) || u32(stats, record+teamWorms) != worms {
			return invalid
		}
		seen[owner] = true
		name := freeName(game[base+2 : base+2+gameNickBytes])
		if name == "" {
			return invalid
		}
		for _, team := range result.Teams {
			if strings.EqualFold(name, team.Name) {
				return FreeResult{Reason: "Mehrere Teams haben denselben Namen."}
			}
		}
		health, ok := freeHealth(stats[record:record+statsTeamBytes], int(worms))
		if !ok {
			return invalid
		}
		result.Teams = append(result.Teams, FreeTeam{Controller: owner, Name: name, Health: health, Forfeited: quit != 0})
	}
	if !seen[0] || !seen[1] {
		return FreeResult{Reason: "Einem Spieler fehlt ein Team."}
	}

	// The original standings compare teams, without combining a player's LP.
	// A positive tie must never be settled by the shuffled team order.
	var best FreeTeam
	var tied, forfeited bool
	for _, team := range result.Teams {
		switch {
		case team.Forfeited:
			forfeited = true
		case team.Health > best.Health:
			best, tied = team, false
		case team.Health == best.Health && team.Health > 0:
			tied = true
		}
	}
	switch {
	case tied:
		result.Reason = "Mehrere Teams liegen mit gleich vielen Lebenspunkten vorn."
	case best.Health > 0:
		result.Winner, result.WinningTeam = players[best.Controller], best.Name
	case forfeited:
		result.Reason = "Nach einer Aufgabe blieb kein eindeutiges Siegerteam."
	default:
		result.Winner, result.Draw = "Unentschieden", true
	}
	return result
}

// ValidFreeName checks the display identity of a Windows-1252 name. The
// pregame and the result reader must agree before the players start a round.
func ValidFreeName(name string) bool {
	return name != "" && strings.TrimSpace(name) == name && !strings.ContainsFunc(name, func(r rune) bool {
		return r == unicode.ReplacementChar || unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
}

func freeName(field []byte) string {
	end := bytes.IndexByte(field, 0)
	if end <= 0 {
		return ""
	}
	name := Decode(field[:end])
	if !ValidFreeName(name) {
		return ""
	}
	return name
}

func freeHealth(record []byte, worms int) (int, bool) {
	var sums [4]uint64
	for w := 0; w < worms; w++ {
		for i, field := range [...]int{wormHealth, wormDamage, wormShots, wormMisses} {
			// Reading signed counters as unsigned also rejects negative values.
			sums[i] += uint64(u32(record, w*wormBytes+field))
			if sums[i] > math.MaxInt32 {
				return 0, false
			}
		}
	}
	return int(sums[0]), sums[3] <= sums[2]
}
