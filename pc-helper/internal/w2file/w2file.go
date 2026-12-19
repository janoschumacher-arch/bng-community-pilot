package w2file

import (
	"encoding/binary"
	"math"
)

// Field offsets of the two round files. Multi-byte numbers are little endian.
const (
	gameControllerCount = 268
	gameControllerFirst = 269
	gameControllerBytes = 66
	gameNickBytes       = 17
	gameLocalController = 3164
	gameTeamCount       = 1127
	gameTeamFirst       = 1128
	gameTeamBytes       = 264

	statsRoundStatus     = 0x0C
	statsSeconds         = 0x10
	statsTeamFirst       = 0x18
	statsTeamBytes       = 0x2EC
	statsTeamCount       = 0x11A0
	statsControllerFlags = 0x11A4

	wormBytes   = 0x44
	wormHealth  = 0x08
	wormDamage  = 0x14
	wormShots   = 0x24
	wormMisses  = 0x28
	teamWorms   = 8 * wormBytes      // 0x220
	teamForfeit = statsTeamBytes - 4 // 0x2E8
)

const (
	completedRound = 3
	maxControllers = 13
	maxTeams       = 6
	maxWorms       = 8
	maxSeconds     = 86400 // the longest duration the portal accepts
)

// Reasons why a round yields no report. They are stable identifiers; the text
// for the player comes from ReasonText.
const (
	ReasonAmbiguousProcess = "ambiguous-process"
	ReasonGameMissing      = "game-missing"
	ReasonGameStale        = "game-stale"
	ReasonGameChanged      = "game-changed"
	ReasonUnstable         = "unstable"
	ReasonStale            = "stale"
	ReasonPartial          = "partial"
	ReasonFormat           = "format"
	ReasonUnfinished       = "unfinished"
	ReasonNotDuel          = "not-duel"
	ReasonInactive         = "inactive"
	ReasonWrongSide        = "not-pc-guest"
	ReasonIdentity         = "identity"
	ReasonBothForfeit      = "both-forfeit"
	ReasonForfeitTie       = "ambiguous-forfeit"
)

// Role is the side this account takes in a match.
type Role string

const (
	RoleGuest Role = "guest" // the invited PC player
	RoleHost  Role = "host"  // the host of the match
)

// Players names the two portal players of a match. The host plays as controller
// 0 and the invited guest as controller 1, whatever the team order is.
type Players struct {
	Role  Role
	Host  string
	Guest string
}

// Issue is a problem the observation already knows before the files are read.
type Issue struct {
	Reason string
	Detail string
}

// Capture holds what was observed for one round: copies of the files in
// memory and the state of stats.dat before and after the round.
type Capture struct {
	Before    FileState // stats.dat before the round
	After     FileState // stats.dat after the round, while running or after exit
	Stats     []byte    // content of stats.dat after the round
	Game      []byte    // GAME.DAT read at round start
	Processes int       // game processes seen during the round
	Issue     *Issue
}

// Report is what the helper sends to the portal. Winner is "pc" when the
// invited guest wins, "android" when the host wins, or "draw".
type Report struct {
	Winner  string `json:"winner"`
	Seconds int    `json:"seconds"`
}

// Decision is the result of one round. Either Report is set or Reason names
// why no report is allowed. It holds numbers and portal names only; content of
// the game files never enters it.
type Decision struct {
	Report           *Report
	Reason           string
	Detail           string
	Seconds          int
	LocalController  int
	WinnerController int     // -1 for a draw
	Health           [2]int  // LP per controller; a forfeited team counts as 0
	Forfeited        [2]bool // per controller
}

var reasonTexts = map[string]string{
	ReasonAmbiguousProcess: "Kein eindeutiger worms2.exe-Prozess wurde beobachtet. Schließe weitere Instanzen und melde das Ergebnis im Browser.",
	ReasonGameMissing:      "Die Teamdaten (GAME.DAT) der Runde konnten nicht gelesen werden. Melde das Ergebnis im Browser.",
	ReasonGameStale:        "GAME.DAT wurde während des Spiels nicht neu geschrieben; die Runde lässt sich nicht zuordnen. Melde das Ergebnis im Browser.",
	ReasonGameChanged:      "GAME.DAT wurde während des Spiels erneut verändert; die Runde lässt sich nicht zuordnen. Melde das Ergebnis im Browser.",
	ReasonUnstable:         "stats.dat wurde nach Spielende nicht fertig geschrieben. Melde das Ergebnis im Browser.",
	ReasonStale:            "stats.dat fehlt oder ist gegenüber dem Stand vor der Runde unverändert. Die Runde hat kein neues Ergebnis hinterlassen; melde es im Browser.",
	ReasonPartial:          "stats.dat ist unvollständig (abgeschnitten). Melde das Ergebnis im Browser.",
	ReasonFormat:           "Die Spieldateien haben ein unbekanntes Format. Melde das Ergebnis im Browser.",
	ReasonUnfinished:       "Die Runde ist nicht abgeschlossen. Melde das Ergebnis im Browser.",
	ReasonNotDuel:          "Die Runde ist keine Netzwerkrunde mit genau zwei Spielern und zwei Teams. Melde das Ergebnis im Browser.",
	ReasonInactive:         "Einer der beiden Spieler der Runde war inaktiv. Melde das Ergebnis im Browser.",
	ReasonWrongSide:        "Die Spieldateien stammen nicht von der Seite, auf der dein Konto in dieser Begegnung steht (lokaler Controller). Melde das Ergebnis im Browser.",
	ReasonIdentity:         "Die Spielernamen der Runde passen nicht zu den Portal-Spielern der Begegnung. Melde das Ergebnis im Browser.",
	ReasonBothForfeit:      "Beide Teams haben aufgegeben; das Ergebnis ist nicht eindeutig. Melde es im Browser.",
	ReasonForfeitTie:       "Ein Team hat aufgegeben, ohne dass das andere mit LP vorn liegt; das Ergebnis ist nicht eindeutig. Melde es im Browser.",
}

// ReasonText explains a reason to the player.
func ReasonText(reason string) string {
	if text, ok := reasonTexts[reason]; ok {
		return text
	}
	return "Das Ergebnis der Runde ließ sich nicht eindeutig auslesen. Melde und bestätige es wie bisher im Browser."
}

func reject(reason string) Decision {
	return Decision{Reason: reason, Detail: ReasonText(reason), WinnerController: -1}
}

// Decide applies all rules to one observed round.
func Decide(c Capture, p Players) Decision {
	switch {
	case c.Issue != nil:
		return Decision{Reason: c.Issue.Reason, Detail: c.Issue.Detail, WinnerController: -1}
	case c.Processes != 1:
		return reject(ReasonAmbiguousProcess)
	case len(c.Game) == 0:
		return reject(ReasonGameMissing)
	case !c.After.Exists:
		return reject(ReasonStale)
	case c.After.Size > StatsBytes:
		return reject(ReasonFormat)
	case c.After.Size < StatsBytes || len(c.Stats) != StatsBytes:
		return reject(ReasonPartial)
	case c.After.Same(c.Before):
		return reject(ReasonStale)
	}
	return Evaluate(c.Stats, c.Game, p)
}

// Evaluate checks two complete files and maps the round onto the portal
// players. It is the part of Decide that needs no observation.
func Evaluate(stats, game []byte, p Players) Decision {
	if !header(game, GameBytes, "GAME") || !header(stats, StatsBytes, "STAT") {
		return reject(ReasonFormat)
	}
	seconds := int32(u32(stats, statsSeconds))
	teamCount := int32(u32(stats, statsTeamCount))
	wormsForStanding := int32(u32(stats, statsTeamFirst+teamWorms))
	computers := int(game[gameControllerCount])
	local := int(int8(game[gameLocalController]))
	if int32(u32(stats, statsRoundStatus)) != completedRound {
		return reject(ReasonUnfinished)
	}
	if seconds < 0 || seconds > maxSeconds || teamCount < 1 || teamCount > maxTeams ||
		teamCount != int32(game[gameTeamCount]) || wormsForStanding < 0 || wormsForStanding > maxWorms ||
		computers > maxControllers || local < 0 || local >= maxControllers {
		return reject(ReasonFormat)
	}
	network := computers != 0
	active := func(slot int) bool {
		return (!network && slot < 6) || u32(stats, statsControllerFlags+4*slot) != 0
	}
	if !active(0) || !active(local) {
		return reject(ReasonInactive)
	}
	// Only a network round of exactly two controllers with one team each has
	// the two sides the pilot compares.
	if !network || computers != 2 || teamCount != 2 || !active(1) {
		return reject(ReasonNotDuel)
	}
	switch p.Role {
	case RoleGuest:
		if local != 1 {
			return reject(ReasonWrongSide)
		}
	case RoleHost:
		if local != 0 {
			return reject(ReasonWrongSide)
		}
	default:
		return reject(ReasonIdentity)
	}

	var health [2]int64
	var forfeited [2]bool
	var seen [2]bool
	duel, forfeits := true, 0
	for team := 0; team < 2; team++ {
		record := statsTeamFirst + team*statsTeamBytes
		worms := int32(u32(stats, record+teamWorms))
		quit := int32(u32(stats, record+teamForfeit))
		if worms < 0 || worms > maxWorms || quit < 0 || quit > 1 {
			return reject(ReasonFormat)
		}
		// The standings use the worm count of the first team record for both
		// teams, as the Android reference parser does.
		var standing, damage, shots, misses int64
		for worm := 0; worm < int(max32(worms, wormsForStanding)); worm++ {
			base := record + worm*wormBytes
			remaining := int64(int32(u32(stats, base+wormHealth)))
			if remaining < 0 {
				return reject(ReasonFormat)
			}
			if worm < int(wormsForStanding) {
				if remaining > math.MaxInt32-standing {
					return reject(ReasonFormat)
				}
				standing += remaining
			}
			if worm >= int(worms) {
				continue
			}
			for _, field := range []struct {
				offset int
				sum    *int64
			}{{wormDamage, &damage}, {wormShots, &shots}, {wormMisses, &misses}} {
				value := int64(int32(u32(stats, base+field.offset)))
				if value < 0 || value > math.MaxInt32-*field.sum {
					return reject(ReasonFormat)
				}
				*field.sum += value
			}
		}
		if misses > shots {
			return reject(ReasonFormat)
		}
		controller := int(int8(game[gameTeamFirst+team*gameTeamBytes]))
		if controller >= maxControllers {
			return reject(ReasonFormat)
		}
		if controller < 0 || controller > 1 || seen[controller] {
			// Two teams on one controller or a controller outside the match:
			// the teams cannot be assigned to the two players.
			duel = false
			continue
		}
		seen[controller] = true
		forfeited[controller] = quit != 0
		if quit != 0 {
			forfeits++
		} else {
			health[controller] = standing
		}
	}
	if !duel || !seen[0] || !seen[1] {
		return reject(ReasonIdentity)
	}
	hostNick := text(game[gameControllerFirst : gameControllerFirst+gameNickBytes])
	guestNick := text(game[gameControllerFirst+gameControllerBytes : gameControllerFirst+gameControllerBytes+gameNickBytes])
	if !equalName(hostNick, p.Host) || !equalName(guestNick, p.Guest) {
		return reject(ReasonIdentity)
	}
	if forfeits == 2 {
		return reject(ReasonBothForfeit)
	}
	if forfeits == 1 && health[0] == health[1] {
		return reject(ReasonForfeitTie)
	}
	winner, winnerController := "draw", -1
	if health[0] != health[1] {
		if health[0] > health[1] {
			winner, winnerController = "android", 0
		} else {
			winner, winnerController = "pc", 1
		}
	}
	return Decision{
		Report:           &Report{Winner: winner, Seconds: int(seconds)},
		Seconds:          int(seconds),
		LocalController:  local,
		WinnerController: winnerController,
		Health:           [2]int{int(health[0]), int(health[1])},
		Forfeited:        forfeited,
	}
}

// DuelTeamsMatch checks the local labels for an already evaluated duel.
// Decide establishes the result independently. Only display team details
// when the prepared teams and worm counts match the two shuffled records.
func DuelTeamsMatch(game, stats []byte, names [2]string) bool {
	if !IsGameFile(game) || !IsCompletedStats(stats) || game[gameControllerCount] != 2 ||
		game[gameTeamCount] != 2 || u32(stats, statsTeamCount) != 2 {
		return false
	}
	worms := u32(stats, statsTeamFirst+teamWorms)
	if worms == 0 || worms > maxWorms {
		return false
	}
	var seen [2]bool
	for slot := range 2 {
		base := gameTeamFirst + slot*gameTeamBytes
		controller := game[base]
		if controller > 1 || seen[controller] || names[controller] == "" ||
			freeName(game[base+2:base+2+gameNickBytes]) != names[controller] ||
			game[base+262] != byte(worms) || u32(stats, statsTeamFirst+slot*statsTeamBytes+teamWorms) != worms {
			return false
		}
		seen[controller] = true
	}
	return true
}

func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func u32(b []byte, offset int) uint32 {
	return binary.LittleEndian.Uint32(b[offset : offset+4])
}

func header(b []byte, length int, magic string) bool {
	if len(b) != length {
		return false
	}
	return string(b[0:4]) == magic && u32(b, 4) == uint32(length) && u32(b, 8) == fileVersion
}

// IsCompletedStats reports whether content is a complete known stats.dat whose
// round state is completed. Identity and winner checks remain in Decide.
func IsCompletedStats(content []byte) bool {
	return header(content, StatsBytes, "STAT") &&
		int32(u32(content, statsRoundStatus)) == completedRound
}

// IsGameFile reports whether the content is a complete GAME.DAT of the known
// version, without looking at the round it describes.
func IsGameFile(content []byte) bool { return header(content, GameBytes, "GAME") }
