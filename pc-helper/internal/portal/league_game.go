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
	Personal  bool     `json:"personal,omitempty"`
	PostLink  bool     `json:"postLink,omitempty"`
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
	return c.loadLeagueGame(ctx, token, target, &leagueGameReply{})
}

func (c *Client) queryLeagueGame(ctx context.Context, token, mode, id string, s *leagueGameReply) error {
	q := url.Values{"mode": {mode}, "id": {id}}
	return c.callQuery(ctx, http.MethodGet, "/api/client/league/game", q, token, nil, s)
}

func (c *Client) loadLeagueGame(ctx context.Context, token string, target leagueGameTarget, s *leagueGameReply) (*LeagueGameDetail, error) {
	if token == "" || strings.ContainsAny(token, " \t\r\n") || (target.mode != "bng" && target.mode != "roper") ||
		!idPattern.MatchString(target.id) || !gameRef.MatchString(target.ref) ||
		target.player < 1 || target.player >= 1<<53 || !profileName(target.players[target.player]) ||
		(target.source == "profile" || target.source == "rivals") != (target.profile != nil) {
		return nil, c.protocol("ungültige Auswahl der Ligapartie")
	}
	switch target.source {
	case "profile", "rivals", "streak", "elo", "rate", "reign":
	case "post":
		if target.postAt < 1 || target.postAt > 8640000000000000 {
			return nil, c.protocol("ungültiger Zeitpunkt des Beitrags")
		}
	default:
		return nil, c.protocol("ungültige Herkunft der Ligapartie")
	}
	if err := c.queryLeagueGame(ctx, token, target.mode, target.id, s); err != nil {
		return nil, err
	}
	// gameInfo selects a globally unique series by ID. Only an off-page
	// post lacks a known mode. The query uses its profile mode, but the
	// confirmed series decides which league and opponent to display.
	if target.source == "post" {
		if (s.Mode != "bng" && s.Mode != "roper") || s.At > target.postAt {
			return nil, c.protocol("die Begegnung passt nicht zum Profilbeitrag")
		}
		target.mode = s.Mode
	}
	detail := s.checkedResult(target)
	if detail == nil {
		return nil, c.protocol("die abgeschlossene Ligapartie passt nicht zum ausgewählten Eintrag")
	}
	if detail.PostLink {
		other := s.Android
		if other == target.player {
			other = s.PC
		}
		if err := c.resolvePostRival(ctx, token, target, other); err != nil {
			return nil, err
		}
	}
	if !s.bindPlayers(detail, target) {
		return nil, c.protocol("die abgeschlossene Ligapartie passt nicht zum ausgewählten Eintrag")
	}
	return detail, nil
}

// Resolve only the other participant of an already checked game. A public
// preview identifies unranked players too, without paging through histories.
func (c *Client) resolvePostRival(ctx context.Context, token string, target leagueGameTarget, other int64) error {
	q := url.Values{"id": {strconv.FormatInt(other, 10)}, "mode": {target.mode}, "preview": {"1"}}
	var rival profileIdentity
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/profile", q, token, nil, &rival); err != nil {
		return err
	}
	name := rival.Player.Name
	if !profileName(name) || !rival.matches(target.mode, name) || rival.Player.ID != other {
		return c.protocol("das Gegnerprofil passt nicht zur verknüpften Partie")
	}
	for id, known := range target.players {
		if id == other && known != name || id != other && strings.EqualFold(known, name) {
			return c.protocol("widersprüchliche Spielerzuordnung zur verknüpften Partie")
		}
	}
	target.players[other] = name
	return nil
}

// Cup reconciliation calls detail directly. Its history already identifies
// both players, so it must always get the full name and score checks.
func (s leagueGameReply) detail(target leagueGameTarget) *LeagueGameDetail {
	d := s.checkedResult(target)
	if d == nil || !s.bindPlayers(d, target) {
		return nil
	}
	return d
}

func (s leagueGameReply) bindPlayers(d *LeagueGameDetail, target leagueGameTarget) bool {
	d.Host, d.Guest = target.players[s.Android], target.players[s.PC]
	return profileName(d.Host) && profileName(d.Guest) && !strings.EqualFold(d.Host, d.Guest) &&
		d.matches(target, s.Android == target.player)
}

// Validate the game before using either participant in another request.
// Preserve the validated match ID for a later private read by the same caller.
func (s *leagueGameReply) checkedResult(target leagueGameTarget) *LeagueGameDetail {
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
	if v == nil ||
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
		PostLink: target.source == "post", HostWins: v.HostWins, GuestWins: v.GuestWins, Draws: v.Draws,
		At: at, Seconds: *s.Seconds, Rounds: make([]string, len(s.Rounds)),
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
	case "post":
		return d.PostLink
	case "profile", "rivals":
		g := target.profile
		if target.source == "rivals" && !d.Rated {
			return false
		}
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
