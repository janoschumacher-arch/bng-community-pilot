package portal

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
)

// A link identifies one displayed row in one session. The browser cannot
// supply a series ID. Each click rebuilds the source view and uses only a
// matching row from the current authenticated response. No session cache.
type leagueGameTarget struct {
	id, mode, ref string
	players       map[int64]string
	player        int64
	source        string
	profile       *LeagueGame
	profileRounds []*int64
	profileCup    json.RawMessage
	reignStart    int64
}

type gameSelection struct {
	ref    string
	target *leagueGameTarget
}

var ErrLeagueGameChanged = errors.New("Die ausgewählte Partie ist in dieser Ansicht nicht mehr verfügbar. Lade die Ansicht erneut.")

var gameRef = regexp.MustCompile("^[a-f0-9]{64}$")

// The domain separator and typed fields bind this reference to the view,
// page/period, player, series and visible data. Never log the input.
func (t leagueGameTarget) reference(token string, scope int, rival int64, row any) string {
	mac := hmac.New(sha256.New, []byte(token))
	if err := json.NewEncoder(mac).Encode([]any{"bngpilot/league-game/v1", t.mode, t.source, scope, t.player, rival, t.id, t.profileRounds, t.profileCup, row}); err != nil {
		return ""
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *gameSelection) mark(t leagueGameTarget, token string, scope int, rival int64, row any) string {
	t.ref = t.reference(token, scope, rival, row)
	if s != nil && t.ref == s.ref {
		s.target = &t
	}
	return t.ref
}

func (p leagueProfileReply) linkGames(token string, profile *LeagueProfile, pick *gameSelection) {
	for i := range profile.History.Entries {
		entry := &profile.History.Entries[i]
		g := p.History.Entries[i]
		target := leagueGameTarget{id: g.ID, mode: p.Mode, player: p.Player.ID, source: "profile", profile: entry, profileRounds: g.Rounds, profileCup: g.Cup}
		if pick != nil {
			target.players = map[int64]string{p.Player.ID: p.Player.Name, g.Rival: g.Name}
		}
		entry.Ref = pick.mark(target, token, profile.History.Page, g.Rival, entry)
	}
}

func (r leagueRecordsReply) linkGames(token string, table *LeagueTable, book *LeagueRecords, pick *gameSelection) {
	byID := make(map[int64]leagueRecordRow, len(r.Rows))
	for _, row := range r.Rows {
		byID[row.ID] = row
	}
	var players map[int64]string
	if pick != nil {
		players = make(map[int64]string, len(table.byName))
		for name, id := range table.byName {
			players[id] = name
		}
	}
	// Use only the final top-ten lists, after sorting and thresholds.
	for _, list := range []struct {
		kind  string
		items []LeagueRecordEntry
	}{
		{"streak", book.Streaks}, {"elo", book.Elo}, {"rate", book.Rates},
	} {
		for i := range list.items {
			entry := &list.items[i]
			id := table.playerID(entry.Name)
			row := byID[id]
			game := row.Last
			switch list.kind {
			case "streak":
				game = row.Run
			case "elo":
				game = row.Peak
			}
			target := leagueGameTarget{id: game, mode: book.Mode, player: id, players: players, source: list.kind}
			entry.Ref = pick.mark(target, token, book.Days, 0, entry)
		}
	}
	for i := range book.Reigns {
		entry := &book.Reigns[i]
		// The public view presents the validated reigns newest first.
		reign := r.Reigns[len(r.Reigns)-1-i]
		target := leagueGameTarget{id: reign.ID, mode: book.Mode, player: reign.Player, players: players, source: "reign", reignStart: reign.Start}
		entry.Ref = pick.mark(target, token, book.Days, 0, entry)
	}
}

func ValidGameSelection(r CommunityRequest) bool {
	if !gameRef.MatchString(r.Ref) || (r.Mode != "bng" && r.Mode != "roper") {
		return false
	}
	if r.Name == "" {
		return r.Page == 0 && ValidRecordPeriod(r.Days)
	}
	return profileName(r.Name) && r.Days == 0 && r.Page >= 0 && r.Page <= 1000000
}

func (c *Client) LeagueGame(ctx context.Context, token, account string, r CommunityRequest) (*LeagueGameDetail, error) {
	if r.Action != "league-game" || !ValidGameSelection(r) || !profileName(account) {
		return nil, c.protocol("ungültige Auswahl der Ligapartie")
	}
	pick := &gameSelection{ref: r.Ref}
	var err error
	if r.Name == "" {
		_, err = c.leagueRecords(ctx, token, r.Mode, r.Days, pick)
	} else {
		_, err = c.leagueProfile(ctx, token, account, r.Name, r.Mode, r.Page, pick)
	}
	if err != nil {
		return nil, err
	}
	if pick.target == nil {
		return nil, ErrLeagueGameChanged
	}
	return c.readLeagueGame(ctx, token, *pick.target)
}
