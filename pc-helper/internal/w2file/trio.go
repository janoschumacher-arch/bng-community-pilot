package w2file

import (
	"bytes"
	"encoding/binary"
	"strings"
)

// TrioPlayers binds a local free game to its independently known lineup.
// Both arrays use controller order (host, first guest, second guest), not
// DirectPlay IDs or the shuffled order of the three team records.
type TrioPlayers struct {
	Names, Teams    [3]string
	LocalController int
}

// EvaluateFreeTrio reads one local view of the one-worm laboratory round.
// STATS has no player names or round ID. Callers must verify a clean process
// exit, the original GAME and a fresh stable STATS in that private profile.
// Only EvaluateFreeTrioRound checks agreement between all three views.
func EvaluateFreeTrio(stats, game []byte, p TrioPlayers) FreeResult {
	return evaluateGroup(stats, game, p.Names[:], p.Teams[:], p.LocalController, false)
}

// EvaluateTrioResult is only for the local free-game view. In contrast to
// the natural-finish laboratory check, it accepts an explicit surrender.
func EvaluateTrioResult(stats, game []byte, p TrioPlayers) FreeResult {
	return EvaluateFreeGroupResult(stats, game, p.Names[:], p.Teams[:], p.LocalController)
}

// EvaluateFreeGroupResult reads the result for one controller of a free round
// with one team per player. The caller verifies the process and fresh files.
func EvaluateFreeGroupResult(stats, game []byte, names, teamNames []string, localController int) FreeResult {
	return evaluateGroup(stats, game, names, teamNames, localController, true)
}

func evaluateGroup(stats, game []byte, names, teamNames []string, localController int, menu bool) FreeResult {
	invalid := FreeResult{Reason: "Die Rundendaten sind unvollständig oder widersprüchlich."}
	count := len(names)
	if count < 3 || count > maxTeams || len(teamNames) != count ||
		!IsGameFile(game) || !header(stats, StatsBytes, "STAT") {
		return invalid
	}
	if u32(stats, statsRoundStatus) != completedRound {
		return FreeResult{Reason: "Die Partie wurde nicht abgeschlossen."}
	}
	// Only the laboratory's natural-end probe stops after 23 minutes.
	// Sudden death in the menu is subject to the regular file sanity limit.
	limit := uint32(maxSeconds)
	if !menu {
		limit = 23 * 60
	}
	seconds := u32(stats, statsSeconds)
	if seconds == 0 || seconds > limit || int(game[gameControllerCount]) != count ||
		int(game[gameTeamCount]) != count || u32(stats, statsTeamCount) != uint32(count) ||
		binary.LittleEndian.Uint16(game[3136:]) != 60 || binary.LittleEndian.Uint16(game[3138:]) != 5 {
		return invalid
	}
	if localController < 0 || localController >= count || int(game[gameLocalController]) != localController {
		return FreeResult{Reason: "Die Spieldatei gehört nicht zum erwarteten lokalen Spieler."}
	}
	for i := 0; i < maxControllers; i++ {
		flag := u32(stats, statsControllerFlags+4*i)
		if i < count && flag != 1 || i >= count && flag != 0 {
			return FreeResult{Reason: "Es müssen genau die vereinbarten Spieler aktiv sein."}
		}
	}
	for i, name := range names {
		at := gameControllerFirst + i*gameControllerBytes
		if !trioName(game[at:at+gameNickBytes], name) {
			return FreeResult{Reason: "Die Spielernamen passen nicht zur Aufstellung."}
		}
		for j := 0; j < i; j++ {
			if strings.EqualFold(name, names[j]) || strings.EqualFold(teamNames[i], teamNames[j]) {
				return FreeResult{Reason: "Die Spieler- und Teamnamen müssen eindeutig sein."}
			}
		}
	}

	teams := make([]FreeTeam, count)
	winner := -1
	forfeited := false
	for i := range teams {
		slot := gameTeamFirst + i*gameTeamBytes
		record := statsTeamFirst + i*statsTeamBytes
		owner := int(game[slot])
		if owner >= len(teams) || teams[owner].Name != "" ||
			!trioName(game[slot+2:slot+2+gameNickBytes], teamNames[owner]) {
			return FreeResult{Reason: "Die Teams lassen sich den Spielern nicht eindeutig zuordnen."}
		}
		quit := u32(stats, record+teamForfeit)
		if game[slot+262] != 1 || binary.LittleEndian.Uint16(game[slot+102:]) != 100 ||
			u32(stats, record+teamWorms) != 1 || quit > 1 || !menu && quit != 0 {
			return invalid
		}
		health, ok := freeHealth(stats[record:record+statsTeamBytes], 1)
		if !ok || health > 100 {
			return invalid
		}
		teams[owner] = FreeTeam{Controller: owner, Name: teamNames[owner], Health: health, Forfeited: quit == 1}
		forfeited = forfeited || quit == 1
		if quit == 0 && health > 0 {
			if winner >= 0 {
				return FreeResult{Reason: "Mehrere Teams haben noch Lebenspunkte."}
			}
			winner = owner
		}
	}
	if winner < 0 && menu && !forfeited {
		return FreeResult{Winner: "Unentschieden", Draw: true, Seconds: int(seconds), Teams: teams}
	}
	if winner < 0 {
		return FreeResult{Reason: "Kein Team hat die Partie eindeutig gewonnen."}
	}
	return FreeResult{Winner: names[winner], WinningTeam: teamNames[winner], Seconds: int(seconds), Teams: teams}
}

// The pregame writer clears the whole field. Reject hidden bytes after NUL
// as well as names that only match after trimming or changing case.
func trioName(field []byte, expected string) bool {
	if expected == "" || freeName(field) != expected {
		return false
	}
	for _, b := range field[bytes.IndexByte(field, 0):] {
		if b != 0 {
			return false
		}
	}
	return true
}

// EvaluateFreeTrioRound rejects the entire round on any disagreement.
// A partial result or even two identical winners cannot outvote the third.
func EvaluateFreeTrioRound(games, stats [3][]byte, names, teams [3]string) FreeResult {
	return EvaluateFreeGroupRound(games[:], stats[:], names[:], teams[:])
}

// EvaluateFreeGroupRound requires a natural finish and the same start and
// result on every expected controller. Callers verify the private processes,
// their fresh files and landscape before comparing these data.
func EvaluateFreeGroupRound(games, stats [][]byte, names, teams []string) FreeResult {
	if len(games) != len(names) || len(stats) != len(names) || len(games) < 3 || len(games) > maxTeams {
		return FreeResult{Reason: "Für die vereinbarte Aufstellung fehlen vergleichbare Rundendaten."}
	}
	var first FreeResult
	for i, game := range games {
		view := evaluateGroup(stats[i], game, names, teams, i, false)
		if view.Reason != "" {
			return view
		}
		if i == 0 {
			first = view
			continue
		}
		// The host sees its own virtual address. Guests must agree
		// on the relay name. Only the local controller differs otherwise.
		const hostAddress = gameControllerFirst + gameNickBytes
		const guestStart = gameControllerFirst + gameControllerBytes
		if !bytes.Equal(stats[0], stats[i]) || !bytes.Equal(games[0][:hostAddress], game[:hostAddress]) ||
			!bytes.Equal(games[1][hostAddress:guestStart], game[hostAddress:guestStart]) ||
			!bytes.Equal(games[0][guestStart:gameLocalController], game[guestStart:gameLocalController]) ||
			!bytes.Equal(games[0][gameLocalController+1:], game[gameLocalController+1:]) {
			return FreeResult{Reason: "Die Spieler haben unterschiedliche Start- oder Ergebnisdaten."}
		}
	}
	return first
}
