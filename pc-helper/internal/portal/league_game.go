package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// LeagueGameDetail contains only public results and the reference of the
// selected row. In particular, rounds contain roles, never player numbers.
type LeagueGameDetail struct {
	Ref       string   `json:"ref"`
	Mode      string   `json:"mode"`
	Kind      string   `json:"kind"`
	BestOf    int      `json:"bestOf"`
	Rated     bool     `json:"rated"`
	Title     bool     `json:"title"`
	Cup       bool     `json:"cup"`
	Host      string   `json:"host"`
	Guest     string   `json:"guest"`
	HostWins  int      `json:"hostWins"`
	GuestWins int      `json:"guestWins"`
	Draws     int      `json:"draws"`
	At        int64    `json:"at"`
	Seconds   int64    `json:"seconds"`
	Rounds    []string `json:"rounds"`
}

type leagueGameReply struct {
	roundSeriesEntry
	RoundID           json.RawMessage `json:"match"`
	Tournament        json.RawMessage
	Title, Formal     *bool
	InvitationExpired bool
	At                int64
	Started, Ended    *int64
	Seconds           *int64
}

func (c *Client) readLeagueGame(ctx context.Context, token string, target leagueGameTarget) (*LeagueGameDetail, error) {
	if token == "" || strings.ContainsAny(token, " \t\r\n") || (target.mode != "bng" && target.mode != "roper") ||
		!idPattern.MatchString(target.id) || !gameRef.MatchString(target.ref) ||
		target.player < 1 || target.player >= 1<<53 || !profileName(target.players[target.player]) ||
		(target.source == "profile") != (target.profile != nil) {
		return nil, c.protocol("ungültige Auswahl der Ligapartie")
	}
	switch target.source {
	case "profile", "streak", "elo", "rate", "reign":
	default:
		return nil, c.protocol("ungültige Herkunft der Ligapartie")
	}
	var s leagueGameReply
	q := url.Values{"mode": {target.mode}, "id": {target.id}}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/game", q, token, nil, &s); err != nil {
		return nil, err
	}
	detail := s.detail(target)
	if detail == nil {
		return nil, c.protocol("die abgeschlossene Ligapartie passt nicht zum ausgewählten Eintrag")
	}
	return detail, nil
}

func (s leagueGameReply) detail(target leagueGameTarget) *LeagueGameDetail {
	// gameInfo omits match for spectators. If present, it identifies the
	// last round and cannot substitute for the ID of the selected series.
	if s.ID != target.id || s.Mode != target.mode || s.State != "done" || s.InvitationExpired ||
		(s.Android != target.player && s.PC != target.player) ||
		(s.RoundID != nil && (json.Unmarshal(s.RoundID, &s.Match) != nil || !idPattern.MatchString(s.Match))) {
		return nil
	}
	// The profile and game endpoints must agree even when two different
	// round orders produce exactly the same final score.
	if target.profileRounds != nil && !slices.EqualFunc(s.Rounds, target.profileRounds, func(a, b *int64) bool {
		if a == nil || b == nil {
			return a == b
		}
		return *a == *b
	}) {
		return nil
	}
	v := s.view()
	host, guest := target.players[s.Android], target.players[s.PC]
	if v == nil || !profileName(host) || !profileName(guest) || strings.EqualFold(host, guest) ||
		s.Title == nil || s.Formal == nil || s.Seconds == nil || *s.Seconds < 0 || *s.Seconds > 86400*int64(len(s.Rounds)) {
		return nil
	}
	// A rated cup series may also be sanctioned as a title or formal
	// match. The portal keeps kind=cup in both cases.
	cup := s.Kind == "cup"
	if cup {
		var id, expected string
		if json.Unmarshal(s.Tournament, &id) != nil || !idPattern.MatchString(id) ||
			target.profile != nil && (json.Unmarshal(target.profileCup, &expected) != nil || expected != id) ||
			(*s.Title && *s.Formal) || ((*s.Title || *s.Formal) && (!v.Rated || v.BestOf != 3)) {
			return nil
		}
	} else if string(s.Tournament) != "null" || *s.Title != (s.Kind == "title") || *s.Formal != (s.Kind == "formal") {
		return nil
	}
	// Profiles and reigns use the end of play, falling back to the time
	// of confirmation. Neither depends on the clock of this PC.
	at := s.At
	if s.Ended != nil {
		at = *s.Ended
	}
	if at < 1 || at > s.At || s.At > 8640000000000000 || (s.Started != nil && (*s.Started < 1 || *s.Started > at)) {
		return nil
	}
	d := &LeagueGameDetail{
		Ref: target.ref, Mode: v.Mode, Kind: v.Kind, BestOf: v.BestOf, Rated: v.Rated, Title: *s.Title, Cup: cup,
		Host: host, Guest: guest, HostWins: v.HostWins, GuestWins: v.GuestWins, Draws: v.Draws,
		At: at, Seconds: *s.Seconds, Rounds: make([]string, len(s.Rounds)),
	}
	if !d.matches(target, s.Android == target.player) {
		return nil
	}
	for i, winner := range s.Rounds {
		switch {
		case winner == nil:
			d.Rounds[i] = "draw"
		case *winner == s.Android:
			d.Rounds[i] = "host"
		default: // view has already checked both participants.
			d.Rounds[i] = "guest"
		}
	}
	return d
}

func (d LeagueGameDetail) matches(target leagueGameTarget, isHost bool) bool {
	wins, losses, opponent := d.HostWins, d.GuestWins, d.Guest
	if !isHost {
		wins, losses, opponent = d.GuestWins, d.HostWins, d.Host
	}
	switch target.source {
	case "profile":
		g := target.profile
		result := "U"
		if wins > losses {
			result = "S"
		} else if wins < losses {
			result = "N"
		}
		return g.Name == opponent && g.At == d.At && g.Result == result && g.Score == strconv.Itoa(wins)+":"+strconv.Itoa(losses) &&
			g.Rated == d.Rated && g.Title == d.Title && g.Cup == d.Cup
	case "streak":
		return d.Rated && wins > losses
	case "reign":
		return d.Rated && d.Title && wins > losses && target.reignStart == d.At
	case "elo", "rate":
		// The peak and last result in a period need not be victories.
		return d.Rated
	}
	return false
}
