package netmenu

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"bngpilot/pc-helper/internal/w2file"
)

// Construct both files independently of the parser. Each digit is the
// controller of a team in shuffled GAME.DAT order. Slot zero survives.
func freeResultFiles(owners string, hosting bool) (Result, []byte, []byte) {
	game, stats := make([]byte, w2file.GameBytes), make([]byte, w2file.StatsBytes)
	put := binary.LittleEndian.PutUint32
	copy(game, "GAME")
	copy(stats, "STAT")
	for _, b := range [][]byte{game, stats} {
		put(b[4:], uint32(len(b)))
		put(b[8:], 0x500)
	}
	r := Result{Host: "Nora", Guest: "Paul", Hosting: hosting, MultiTeam: true}
	game[268], game[1127] = 2, byte(len(owners))
	copy(game[269:], r.Host)
	copy(game[335:], r.Guest)
	if !hosting {
		game[3164] = 1
	}
	put(stats[12:], 3)
	put(stats[16:], 28)
	put(stats[0x11a0:], uint32(len(owners)))
	put(stats[0x11a4:], 1)
	put(stats[0x11a8:], 1)
	for i := range len(owners) {
		slot, record := 1128+i*264, 0x18+i*0x2ec
		game[slot], game[slot+262] = owners[i]-'0', 1
		game[slot+2] = 'A' + byte(i)
		put(stats[record+0x220:], 1)
	}
	put(stats[0x18+8:], 81)
	r.gameHash = sha256.Sum256(game)
	return r, game, stats
}

func readFreeFiles(t *testing.T, r Result, game, stats []byte, exit error) Result {
	t.Helper()
	dir := t.TempDir()
	data := filepath.Join(dir, "DATA")
	if err := os.Mkdir(data, 0700); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"GAME.DAT": game, "STATS.DAT": stats} {
		if err := os.WriteFile(filepath.Join(data, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return readResult(dir, r, exit)
}

func TestReadResultFreeFourTeams(t *testing.T) {
	want := []w2file.FreeTeam{
		{Controller: 1, Name: "A", Health: 81},
		{Controller: 0, Name: "B"},
		{Controller: 0, Name: "C"},
		{Controller: 1, Name: "D"},
	}
	for _, hosting := range []bool{true, false} {
		r, game, stats := freeResultFiles("1001", hosting)
		got := readFreeFiles(t, r, game, stats, nil)
		if got.Reason != "" || !got.MultiTeam || got.MatchID != "" || got.Winner != r.Guest ||
			got.WinningTeam != "A" || got.Seconds != 28 || !slices.Equal(got.Teams, want) {
			t.Fatalf("hosting=%t: %+v", hosting, got)
		}
	}
}

func TestReadResultDistinguishesDrawFromPlayerName(t *testing.T) {
	for _, owners := range []string{"10", "1001"} {
		t.Run(owners, func(t *testing.T) {
			t.Parallel()
			r, game, stats := freeResultFiles(owners, true)
			r.MultiTeam = len(owners) == 4
			r.Guest = "Unentschieden"
			copy(game[335:], r.Guest)
			r.gameHash = sha256.Sum256(game)
			win := readFreeFiles(t, r, game, stats, nil)
			if win.Reason != "" || win.Draw || win.Winner != r.Guest || r.MultiTeam && win.WinningTeam != "A" {
				t.Fatalf("winner treated as draw: %+v", win)
			}
			binary.LittleEndian.PutUint32(stats[0x18+8:], 0)
			draw := readFreeFiles(t, r, game, stats, nil)
			if draw.Reason != "" || !draw.Draw || draw.Winner != "Unentschieden" || draw.WinningTeam != "" {
				t.Fatalf("draw treated as win: %+v", draw)
			}
		})
	}
}

func TestReadResultFreeRequiresTwoTeamsPerPlayer(t *testing.T) {
	for _, owners := range []string{"100", "1000", "0111", "10010", "100101"} {
		t.Run(owners, func(t *testing.T) {
			t.Parallel()
			r, game, stats := freeResultFiles(owners, true)
			p := w2file.Players{Role: w2file.RoleHost, Host: r.Host, Guest: r.Guest}
			if d := w2file.EvaluateFreeTeams(stats, game, p); d.Winner == "" {
				t.Fatal("fixture is not a valid generic free round", d)
			}
			if d := w2file.Evaluate(stats, game, p); d.Report != nil || d.Reason != w2file.ReasonNotDuel {
				t.Fatal("league accepted a multi-team round", d)
			}
			rejectFreeResult(t, readFreeFiles(t, r, game, stats, nil))
		})
	}
}

func TestReadResultFreeRequiresMatchingLaunchAndCleanExit(t *testing.T) {
	for _, name := range []string{"aborted", "unfinished", "truncated", "bad stats", "different seed",
		"missing hash", "wrong role", "wrong player", "paired", "strict league", "two teams"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, game, stats := freeResultFiles("1001", true)
			var exit error
			switch name {
			case "aborted":
				exit = errors.New("exit status 1")
			case "unfinished":
				stats[12] = 1
			case "truncated":
				stats = stats[:len(stats)-1]
			case "bad stats":
				stats[0] = 0
			case "different seed":
				game[3160]++ // valid roster, wrong launch hash
			case "missing hash":
				r.gameHash = [32]byte{}
			case "wrong role":
				r.Hosting = false
			case "wrong player":
				r.Host = "Mira"
			case "paired":
				r.MatchID = "league"
			case "strict league":
				r.MatchID, r.MultiTeam = "league", false
			case "two teams":
				r, game, stats = freeResultFiles("10", true)
			}
			rejectFreeResult(t, readFreeFiles(t, r, game, stats, exit))
		})
	}
}

func TestPortalResultRequiresAgreedRound(t *testing.T) {
	r, game, stats := freeResultFiles("10", true)
	r.MultiTeam = false
	r.MatchID = "match"
	if got := readFreeFiles(t, r, game, stats, nil); got.Winner != r.Guest || got.Reason != "" {
		t.Fatal(got)
	}
	game[3160]++
	rejectFreeResult(t, readFreeFiles(t, r, game, stats, nil))
	game[3160]--
	r.gameHash = [32]byte{}
	rejectFreeResult(t, readFreeFiles(t, r, game, stats, nil))
}

func rejectFreeResult(t *testing.T, result Result) {
	t.Helper()
	if result.Winner != "" || result.WinningTeam != "" || len(result.Teams) != 0 ||
		result.Seconds != 0 || result.Reason == "" {
		t.Fatalf("unexpected local result: %+v", result)
	}
}
