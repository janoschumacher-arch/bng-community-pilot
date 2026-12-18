package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// The controller issues Ref for the displayed choice. Neither a reference
// nor a raw destination supplied by the window belongs in the league POST.
type PausedSeries struct {
	Series SeriesView `json:"series"`
	Round  TitleMatch `json:"round"`
	Ref    string     `json:"ref,omitempty"`
}

// ValidChoice checks the exact, unreferenced card before it may be offered
// to a user. A series can be interrupted even before its first confirmed win.
func (p PausedSeries) ValidChoice(account, mode string) bool {
	return p.Ref == "" && p.Series.Paused && p.Round.State == "cancelled" && validOpenSeriesCard(account, mode, p.Series, p.Round)
}

func validOpenSeriesCard(account, mode string, s SeriesView, m TitleMatch) bool {
	if s.Mode != mode || (mode != "bng" && mode != "roper") ||
		s.State != "open" || !idPattern.MatchString(s.ID) || !idPattern.MatchString(s.MatchID) ||
		s.HostWins < 0 || s.GuestWins < 0 || s.Draws < 0 || s.HostWins > 1 || s.GuestWins > 1 ||
		(s.BestOf != 1 && s.BestOf != 3) || (s.BestOf == 1 || s.ID == s.MatchID) && (s.HostWins != 0 || s.GuestWins != 0 || s.Draws != 0) ||
		m.ID != s.MatchID || m.Mode != mode || m.Tournament != (s.Kind == "cup") || m.AppPaired && mode != "bng" ||
		!profileName(m.Host) || !profileName(m.Opponent) || strings.EqualFold(m.Host, m.Opponent) ||
		!(m.Role == RoleHost && m.Host == account || m.Role == RoleGuest && m.Opponent == account) ||
		serverTexts[m.Server] == "" || !linkedRoom.MatchString(m.Room) || strings.TrimSpace(m.Room) != m.Room ||
		!linkedRoom.MatchString(m.Game) || strings.TrimSpace(m.Game) != m.Game {
		return false
	}
	switch s.Kind {
	case "regular", "cup":
		return true
	case "friendly":
		return !s.Rated
	case "rematch":
		return s.Rated
	case "title", "formal", "qualifier":
		return s.Rated && s.BestOf == 3
	}
	return false
}

// Replaces keeps all immutable terms, including roles, scores and lobby,
// and permits only a fresh reservation without an inherited app pairing.
func (p PausedSeries) Replaces(old PausedSeries) bool {
	if p.Ref != "" || !idPattern.MatchString(p.Round.ID) || p.Round.ID == old.Series.ID || p.Round.ID == old.Round.ID ||
		p.Round.Game == old.Round.Game || !linkedRoom.MatchString(p.Round.Game) || strings.TrimSpace(p.Round.Game) != p.Round.Game {
		return false
	}
	old.Series.MatchID, old.Series.Paused = p.Round.ID, false
	old.Round.ID, old.Round.Game, old.Round.State, old.Round.AppPaired = p.Round.ID, p.Round.Game, "reserved", false
	return p == old
}

var (
	ErrResumeChanged     = errors.New("Die Serie hat sich geändert. Bitte aktualisiere die Übersicht.")
	ErrResumeUnconfirmed = errors.New("Die Fortsetzung ist nicht bestätigt. Prüfe die aktuellen Begegnungen.")
	ErrResumeLimit       = errors.New("Mehr als acht Serien sind unterbrochen. Öffne die Übersicht im Portal.")
)

type resumeRow struct {
	roundSeriesEntry
	Started           int64
	Title, Formal     *bool
	Tournament        json.RawMessage
	Interruptions     json.RawMessage
	InvitationExpired bool
}

// The first match and the series share an ID. A replacement, including
// one at 0:0, gets a new match ID. Never select by score or opponent.
func (c *Client) resumeRows(ctx context.Context, token, account, mode string) ([]resumeRow, error) {
	if token == "" || strings.ContainsAny(token, " \r\n\t") || !profileName(account) || (mode != "bng" && mode != "roper") {
		return nil, ErrResumeChanged
	}
	var list struct {
		Mode        string
		Invitations []resumeRow
	}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/match", url.Values{"mode": {mode}}, token, nil, &list); err != nil {
		return nil, seriesReadError(err)
	}
	if list.Mode != mode || list.Invitations == nil {
		return nil, ErrResumeChanged
	}
	seen := make(map[string]bool)
	for _, row := range list.Invitations {
		if !row.uniqueOpen(mode, seen) || row.view() == nil {
			return nil, ErrResumeChanged
		}
	}
	return list.Invitations, nil
}

// A title hearing can suspend a series even while the series itself is
// still open. A sanctioned cup keeps kind=cup and sets the title flag.
func (c *Client) resumeTitle(ctx context.Context, token string, row resumeRow) (bool, error) {
	var plan personalTitleReply
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/title", url.Values{"mode": {row.Mode}}, token, nil, &plan); err != nil {
		return false, err
	}
	if plan.Mode != row.Mode || plan.UnderReview == nil {
		return false, ErrResumeChanged
	}
	if *plan.UnderReview {
		return false, nil
	}
	var pair, slot struct {
		ID, Series             string
		A, B                   int64
		Qualifier, Participant *bool
		Ready, Official        *bool
	}
	if plan.Phase != "assigned" || json.Unmarshal(plan.Pair, &pair) != nil || json.Unmarshal(plan.Appointment, &slot) != nil ||
		!idPattern.MatchString(pair.ID) || pair.ID != slot.ID || pair.Series != row.ID || slot.Series != row.ID ||
		pair.A != slot.A || pair.B != slot.B || !(pair.A == row.PC && pair.B == row.Android || pair.A == row.Android && pair.B == row.PC) ||
		slot.Participant == nil || !*slot.Participant || slot.Official == nil || *slot.Official ||
		pair.Ready == nil || *pair.Ready || slot.Qualifier == nil || pair.Qualifier == nil ||
		*slot.Qualifier != *pair.Qualifier || *pair.Qualifier != (row.Kind == "qualifier") {
		return false, ErrResumeChanged
	}
	return true, nil
}

// Community(match) is an authenticated read by exact ID. It remains
// available when the cancelled attempt has fallen out of Home's last 30.
// The caller must check the state and reporting fields for its transition.
func (c *Client) seriesMatch(ctx context.Context, token, account string, row resumeRow) (*Match, error) {
	if row.Started < 1 || row.Started > 8640000000000000 || row.InvitationExpired || row.Title == nil || row.Formal == nil {
		return nil, ErrResumeChanged
	}
	var cup string
	if row.Kind == "cup" {
		if json.Unmarshal(row.Tournament, &cup) != nil || !idPattern.MatchString(cup) ||
			*row.Title && *row.Formal || (*row.Title || *row.Formal) && (row.Rated == nil || !*row.Rated || row.BestOf != 3) {
			return nil, ErrResumeChanged
		}
	} else if string(row.Tournament) != "null" || *row.Title != (row.Kind == "title") || *row.Formal != (row.Kind == "formal") {
		return nil, ErrResumeChanged
	}
	if row.State == "open" && (*row.Title || row.Kind == "qualifier") {
		if allowed, err := c.resumeTitle(ctx, token, row); !allowed || err != nil {
			return nil, err
		}
	}
	data, err := c.Community(ctx, token, CommunityRequest{Action: "match", ID: row.Match})
	if err != nil {
		return nil, err
	}
	m := data.Match
	if m == nil || m.Self() != account || !profileName(m.Host) || !profileName(m.Opponent) || strings.EqualFold(m.Host, m.Opponent) ||
		m.Mode != row.Mode || serverTexts[m.Server] == "" || !linkedRoom.MatchString(m.Room) || strings.TrimSpace(m.Room) != m.Room ||
		!linkedRoom.MatchString(m.Game) || strings.TrimSpace(m.Game) != m.Game ||
		m.Tournament != (cup != "") || data.TournamentID != cup || m.Winner != nil || m.Seconds != nil || m.HostUntil != nil ||
		m.AppPaired && m.Mode != "bng" {
		return nil, ErrResumeChanged
	}
	return m, nil
}

func seriesRound(m *Match) TitleMatch {
	return TitleMatch{
		ID: m.ID, Game: m.Game, Mode: m.Mode, State: m.State, Role: m.Role, Server: m.Server, Room: m.Room,
		Host: m.Host, Opponent: m.Opponent, AppPaired: m.AppPaired, Tournament: m.Tournament,
	}
}

func (c *Client) resumeCard(ctx context.Context, token, account string, row resumeRow, paused bool) (*PausedSeries, error) {
	v := row.view()
	if v == nil || row.State != "open" || v.Paused != paused || string(row.Paused) != strconv.FormatBool(paused) {
		return nil, ErrResumeChanged
	}
	m, err := c.seriesMatch(ctx, token, account, row)
	if err != nil || m == nil {
		return nil, err
	}
	if paused {
		// A cancelled Android round can still carry its old pairing flag.
		if m.State != "cancelled" || len(m.Actions) != 0 || m.HostState != nil && *m.HostState != PresenceClosed {
			return nil, ErrResumeChanged
		}
	} else if m.State != "reserved" || m.AppPaired || m.HostState != nil || m.PCWinner != nil || m.PCSeconds != nil {
		return nil, ErrResumeChanged
	}
	return &PausedSeries{Series: *v, Round: seriesRound(m)}, nil
}

// PausedSeries returns nil only for an unsupported league endpoint. Never
// silently truncate the list or fan out into unbounded match lookups.
func (c *Client) PausedSeries(ctx context.Context, token, account, mode string) ([]PausedSeries, error) {
	rows, err := c.resumeRows(ctx, token, account, mode)
	if err != nil || rows == nil {
		return nil, err
	}
	paused := make([]resumeRow, 0)
	for _, row := range rows {
		if row.State == "open" && string(row.Paused) == "true" {
			if len(paused) == 8 {
				return nil, ErrResumeLimit
			}
			paused = append(paused, row)
		}
	}
	result := make([]PausedSeries, 0, len(paused))
	for _, row := range paused {
		card, err := c.resumeCard(ctx, token, account, row, true)
		if err != nil {
			return nil, err
		}
		if card != nil {
			result = append(result, *card)
		}
	}
	return result, nil
}

// The opponent's comparison identifies the visiting account. One such
// lookup before writing binds both numeric IDs to the named seats.
func (c *Client) checkResumePlayers(ctx context.Context, token string, row resumeRow, round TitleMatch) error {
	mine, other, name := row.PC, row.Android, round.Host
	if round.Role == RoleHost {
		mine, other, name = row.Android, row.PC, round.Opponent
	}
	var profile struct {
		profileIdentity
		Comparison struct{ Rival int64 }
	}
	q := url.Values{"mode": {row.Mode}, "id": {strconv.FormatInt(other, 10)}}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/profile", q, token, nil, &profile); err != nil {
		return err
	}
	if !profile.matches(row.Mode, name) || profile.Player.ID != other || profile.Comparison.Rival != mine {
		return ErrResumeChanged
	}
	return nil
}

func (r resumeRow) replaces(old resumeRow) bool {
	return r.Match != old.Match && r.Match != old.ID && r.sameHistory(old)
}

func (r resumeRow) sameHistory(old resumeRow) bool {
	return r.ID == old.ID && r.PC == old.PC && r.Android == old.Android && r.Started == old.Started &&
		r.Title != nil && old.Title != nil && *r.Title == *old.Title && r.Formal != nil && old.Formal != nil && *r.Formal == *old.Formal &&
		string(r.Tournament) == string(old.Tournament) && slices.EqualFunc(r.Rounds, old.Rounds, func(a, b *int64) bool {
		if a == nil || b == nil {
			return a == b
		}
		return *a == *b
	})
}

// ResumeSeries sends one conditional mutation. A dropped reply can be
// reconciled only by the original series and its new, still reserved match.
func (c *Client) ResumeSeries(ctx context.Context, token, account string, choice PausedSeries) (*PausedSeries, error) {
	s := choice.Series
	if !choice.ValidChoice(account, s.Mode) {
		return nil, ErrResumeChanged
	}
	before, err := c.resumeRows(ctx, token, account, s.Mode)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(before, func(r resumeRow) bool { return r.ID == s.ID && r.Match == s.MatchID })
	if i < 0 {
		return nil, ErrResumeChanged
	}
	old := before[i]
	current, err := c.resumeCard(ctx, token, account, old, true)
	if err != nil {
		return nil, err
	}
	if current == nil || *current != choice {
		return nil, ErrResumeChanged
	}
	if err := c.checkResumePlayers(ctx, token, old, current.Round); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	body := map[string]string{"action": "resume", "series": s.ID, "match": s.MatchID, "mode": s.Mode}
	var reply struct{ Location string }
	writeErr := c.call(ctx, http.MethodPost, "/api/client/league/match", token, body, &reply)
	var api *APIError
	if errors.As(writeErr, &api) && api.Status >= 400 && api.Status < 500 {
		if api.Status == http.StatusConflict || api.Status == http.StatusNotFound {
			return nil, errors.Join(ErrResumeChanged, writeErr)
		}
		return nil, writeErr
	}
	if ctx.Err() != nil {
		return nil, errors.Join(ErrResumeUnconfirmed, writeErr, ctx.Err())
	}
	after, err := c.resumeRows(ctx, token, account, s.Mode)
	if err != nil {
		return nil, errors.Join(ErrResumeUnconfirmed, err)
	}
	for _, row := range after {
		if !row.replaces(old) {
			continue
		}
		if (writeErr == nil || reply.Location != "") && reply.Location != "/matches/"+row.Match ||
			slices.ContainsFunc(before, func(r resumeRow) bool { return r.ID == row.Match || r.Match == row.Match }) {
			break
		}
		next, err := c.resumeCard(ctx, token, account, row, false)
		if err != nil && !errors.Is(err, ErrResumeChanged) {
			return nil, errors.Join(ErrResumeUnconfirmed, err)
		}
		if next != nil && next.Replaces(choice) {
			return next, nil
		}
	}
	return nil, errors.Join(ErrResumeUnconfirmed, writeErr)
}
