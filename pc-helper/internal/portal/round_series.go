package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// SeriesView deliberately leaves participant IDs and the raw results out of
// the desktop bridge. MatchID is the current round, even when ID was queried.
type SeriesView struct {
	ID        string `json:"id"`
	MatchID   string `json:"matchId"`
	Mode      string `json:"mode"`
	Kind      string `json:"kind"`
	State     string `json:"state"`
	BestOf    int    `json:"bestOf"`
	Rated     bool   `json:"rated"`
	HostWins  int    `json:"hostWins"`
	GuestWins int    `json:"guestWins"`
	Draws     int    `json:"draws"`
	Paused    bool   `json:"paused"`
}

// Only the open-series dialog receives the tournament link. Game details
// and ordinary league actions continue to use the unextended SeriesView.
type CupSeriesView struct {
	SeriesView
	TournamentID string `json:"tournamentId"`
}

func (s SeriesView) ActiveBestOfThree(account, mode string, m TitleMatch) bool {
	return !m.Tournament && s.activeBestOfThree(account, mode, m)
}

func (s CupSeriesView) ActiveBestOfThree(account, mode string, m TitleMatch) bool {
	return m.Tournament && idPattern.MatchString(s.TournamentID) && s.activeBestOfThree(account, mode, m)
}

// A paused series needs a separate, explicit resume.
func (s SeriesView) activeBestOfThree(account, mode string, m TitleMatch) bool {
	return s.BestOf == 3 && !s.Paused &&
		(m.State == "reserved" || m.State == StatePaired || m.State == StateReported) &&
		validOpenSeriesCard(account, mode, s, m)
}

// competition.gameInfo includes match only for the two participants.
// The historical android and pc columns denote host and guest respectively.
type roundSeriesEntry struct {
	ID      string          `json:"id"`
	Match   string          `json:"match"`
	Mode    string          `json:"mode"`
	Kind    string          `json:"kind"`
	State   string          `json:"state"`
	BestOf  int             `json:"bestOf"`
	Rated   *bool           `json:"rated"`
	Android int64           `json:"android"`
	PC      int64           `json:"pc"`
	Rounds  []*int64        `json:"rounds"`
	Winner  json.RawMessage `json:"winner"`
	Paused  json.RawMessage `json:"paused"`
}

// OpenRoundSeries returns the authenticated player's open and review series.
// A nil list without an error means this pilot has no league endpoint.
func (c *Client) OpenRoundSeries(ctx context.Context, token, mode string) ([]SeriesView, error) {
	rows, err := c.openRoundSeries(ctx, token, mode)
	if err != nil || rows == nil {
		return nil, err
	}
	list := make([]SeriesView, len(rows))
	for i := range rows {
		list[i] = rows[i].SeriesView
	}
	return list, nil
}

// OpenRoundSeriesWithCups splits a single authenticated response without
// turning a legacy cup with no tournament UUID into a league invitation.
func (c *Client) OpenRoundSeriesWithCups(ctx context.Context, token, mode string) ([]SeriesView, []CupSeriesView, error) {
	rows, err := c.openRoundSeries(ctx, token, mode)
	if err != nil || rows == nil {
		return nil, nil, err
	}
	list := make([]SeriesView, 0, len(rows))
	var cups []CupSeriesView
	for _, row := range rows {
		if len(row.tournament) == 0 || string(row.tournament) == "null" {
			if row.Kind != "cup" {
				list = append(list, row.SeriesView)
			}
			continue
		}
		var id string
		if row.Kind != "cup" || json.Unmarshal(row.tournament, &id) != nil || !idPattern.MatchString(id) {
			return nil, nil, c.protocol("die Runde gehört nicht zum gewählten Turnier")
		}
		cups = append(cups, CupSeriesView{SeriesView: row.SeriesView, TournamentID: id})
	}
	return list, cups, nil
}

type openRound struct {
	SeriesView
	tournament json.RawMessage
}

// Validate all aliases before using a match, even when it is listed first.
func (c *Client) openRoundSeries(ctx context.Context, token, mode string) ([]openRound, error) {
	if token == "" || strings.ContainsAny(token, " \t\r\n") || (mode != "bng" && mode != "roper") {
		return nil, c.protocol("ungültige Serienabfrage")
	}
	var list struct {
		Mode        string `json:"mode"`
		Invitations []struct {
			roundSeriesEntry
			Tournament json.RawMessage
		} `json:"invitations"`
	}
	q := url.Values{"mode": {mode}}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/match", q, token, nil, &list); err != nil {
		return nil, seriesReadError(err)
	}
	if list.Mode != mode || list.Invitations == nil {
		return nil, c.protocol("die persönliche Serienübersicht ist unvollständig")
	}
	// A series starts with its first round's UUID. Later rounds get new
	// UUIDs. Never resolve conflicting aliases by list order.
	seen := make(map[string]bool)
	open := make([]openRound, 0, len(list.Invitations))
	for _, s := range list.Invitations {
		if !s.uniqueOpen(mode, seen) {
			return nil, c.protocol("die persönliche Serienübersicht ist nicht eindeutig")
		}
		v := s.view()
		if v == nil {
			return nil, c.protocol("ungültiger Stand der offenen Serie")
		}
		open = append(open, openRound{SeriesView: *v, tournament: s.Tournament})
	}
	return open, nil
}

func (s roundSeriesEntry) uniqueOpen(mode string, seen map[string]bool) bool {
	if s.Mode != mode || (s.State != "open" && s.State != "review") ||
		!idPattern.MatchString(s.ID) || !idPattern.MatchString(s.Match) || seen[s.ID] || seen[s.Match] {
		return false
	}
	seen[s.ID], seen[s.Match] = true, true
	return true
}

// RoundSeries reads optional league information for an own match already
// verified by the controller. Older pilots have no league endpoints.
func (c *Client) RoundSeries(ctx context.Context, token, mode, matchID string) (*SeriesView, error) {
	return c.RoundSeriesForMatch(ctx, token, Match{ID: matchID, Mode: mode})
}

// RoundSeriesForMatch also resolves the deciding round of a completed
// best-of-three from authenticated Home. A legacy lookup by ID alone
// carries no match details, so cannot enter the rematch resolver.
func (c *Client) RoundSeriesForMatch(ctx context.Context, token string, source Match) (*SeriesView, error) {
	mode, matchID := source.Mode, source.ID
	if !idPattern.MatchString(matchID) {
		return nil, c.protocol("ungültige Serienabfrage")
	}
	open, err := c.OpenRoundSeries(ctx, token, mode)
	if err != nil || open == nil {
		return nil, err
	}
	for i, s := range open {
		if s.ID == matchID || s.MatchID == matchID {
			return &open[i], nil
		}
	}
	// /game looks up a series ID only. A different round's UUID is not a
	// substitute, even if the participants or scores happen to match.
	q := url.Values{"mode": {mode}, "id": {matchID}}
	var s roundSeriesEntry
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/game", q, token, nil, &s); err != nil {
		var api *APIError
		if !source.linkedSource() || !errors.As(err, &api) || api.Status != http.StatusNotFound {
			return nil, seriesReadError(err)
		}
		plan, err := c.resolveLinkedRematch(ctx, token, source, linkedGame{})
		if errors.Is(err, ErrLinkedRematchUnavailable) || errors.Is(err, errNoLastRound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(open, func(v SeriesView) bool { return v.ID == plan.series || v.MatchID == plan.series }) {
			return nil, c.protocol("die abgeschlossene Serie ist noch als offen eingetragen")
		}
		if plan.view.BestOf != 3 {
			return nil, nil
		}
		return plan.view, nil
	}
	if s.ID != matchID || s.Mode != mode || !idPattern.MatchString(s.Match) ||
		slices.ContainsFunc(open, func(v SeriesView) bool { return v.ID == s.Match || v.MatchID == s.Match }) ||
		(s.State != "done" && s.State != "void" && s.State != "cancelled") {
		return nil, c.protocol("die abgeschlossene Serie gehört nicht zu dieser Begegnung")
	}
	v := s.view()
	if v == nil {
		return nil, c.protocol("ungültiger Stand der abgeschlossenen Serie")
	}
	return v, nil
}

func seriesReadError(err error) error {
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return nil
	}
	return err
}

func (s roundSeriesEntry) view() *SeriesView {
	const maxPlayerID = 1<<53 - 1
	if s.Android < 1 || s.PC < 1 || s.Android > maxPlayerID || s.PC > maxPlayerID || s.Android == s.PC ||
		s.Rated == nil || s.Rounds == nil || (s.BestOf != 1 && s.BestOf != 3) {
		return nil
	}
	switch s.Kind {
	case "regular", "cup": // Both may be unrated.
	case "friendly":
		if *s.Rated {
			return nil
		}
	case "rematch", "title", "formal", "qualifier":
		if !*s.Rated || (s.Kind != "rematch" && s.BestOf != 3) {
			return nil
		}
	default:
		return nil
	}
	v := &SeriesView{ID: s.ID, MatchID: s.Match, Mode: s.Mode, Kind: s.Kind,
		State: s.State, BestOf: s.BestOf, Rated: *s.Rated}
	switch string(s.Paused) {
	case "", "false":
	case "true":
		v.Paused = true
	default:
		return nil
	}
	// Only confirmed rounds enter rounds. Draws can extend a best-of-three
	// past three games. No round may follow the deciding win.
	finished := false
	for _, winner := range s.Rounds {
		if finished {
			return nil
		}
		switch {
		case winner == nil:
			v.Draws++
		case *winner == s.Android:
			v.HostWins++
		case *winner == s.PC:
			v.GuestWins++
		default:
			return nil
		}
		finished = s.BestOf == 1 || v.HostWins == 2 || v.GuestWins == 2
	}
	if finished != (s.State == "done" || s.State == "void") ||
		(s.ID == s.Match && (len(s.Rounds) > 1 || !finished && len(s.Rounds) > 0)) {
		return nil
	}
	if !finished {
		if len(s.Winner) > 0 && string(s.Winner) != "null" {
			return nil
		}
		return v
	}
	var winner *int64
	if v.Paused || json.Unmarshal(s.Winner, &winner) != nil ||
		(v.HostWins == v.GuestWins && winner != nil) ||
		(v.HostWins > v.GuestWins && (winner == nil || *winner != s.Android)) ||
		(v.GuestWins > v.HostWins && (winner == nil || *winner != s.PC)) {
		return nil
	}
	return v
}
