package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Explicit public projection of the authenticated response. Profile editing,
// hidden biographies, drafts and numeric identifiers stay outside Wails.
type LeagueProfile struct {
	Mode          string              `json:"mode"`
	Name          string              `json:"name"`
	Champion      bool                `json:"champion"`
	Motto         string              `json:"motto"`
	Bio           string              `json:"bio"`
	Banner        string              `json:"banner"`
	Accent        string              `json:"accent"`
	Stats         LeagueStats         `json:"stats"`
	History       LeagueHistory       `json:"history"`
	Comparison    *LeagueRecord       `json:"comparison,omitempty"`
	Rivals        bool                `json:"rivals,omitempty"`
	FirstPlayedAt int64               `json:"firstPlayedAt,omitempty"`
	Guestbook     *LeagueGuestbook    `json:"guestbook,omitempty"`
	Shelf         *LeagueShelf        `json:"shelf,omitempty"`
	HonorChoices  []LeagueHonorChoice `json:"honorChoices,omitempty"`
	Sections      []LeagueSection     `json:"sections,omitempty"`
}

type LeagueRecord struct {
	Wins   int `json:"wins"`
	Draws  int `json:"draws"`
	Losses int `json:"losses"`
}

type LeagueStats struct {
	LeagueRecord
	Rank     int      `json:"rank"`
	Elo      int      `json:"elo"`
	Activity int      `json:"activity"`
	Level    string   `json:"level"`
	Form     []string `json:"form"`
}

type LeagueHistory struct {
	Page    int          `json:"page"`
	More    bool         `json:"more"`
	Entries []LeagueGame `json:"entries"`
}

type LeagueGame struct {
	Ref    string `json:"ref,omitempty"`
	At     int64  `json:"at"`
	Name   string `json:"name"`
	Result string `json:"result"`
	Score  string `json:"score"`
	Rated  bool   `json:"rated"`
	Title  bool   `json:"title"`
	Cup    bool   `json:"cup"`
}

type profileIdentity struct {
	Mode   string
	Player struct {
		ID   int64
		Name string
	}
	Private json.RawMessage
}

type leagueProfileReply struct {
	profileIdentity
	Champion            *bool
	Banner, Accent      string
	Motto               *string
	Bio                 *string
	Order               []string
	Posts               json.RawMessage
	Items, Pins, Reigns json.RawMessage
	Stats               struct {
		Rank                               json.RawMessage
		Wins, Draws, Losses, Activity, Elo *int
		Level                              string
		Form                               []string
	}
	History struct {
		Page    *int
		More    *bool
		Entries []struct {
			ID                  string
			Rival               int64
			At                  int64
			Name, Result, Score string
			Rated, Title        *bool
			Cup                 json.RawMessage
			Rounds              []*int64
		}
	}
	Comparison *struct {
		Rival               int64
		Wins, Draws, Losses *int
		First               json.RawMessage
	}
}

func (p profileIdentity) matches(mode, name string) bool {
	return p.Mode == mode && p.Player.Name == name && p.Player.ID > 0 && p.Player.ID < 1<<53 && p.Private == nil
}

var leagueControl = regexp.MustCompile(`[\x00-\x08\x0b-\x1f\x7f-\x{009f}\x{202a}-\x{202e}\x{2066}-\x{2069}]`)
var leagueScore = regexp.MustCompile(`^[0-9]{1,4}:[0-9]{1,4}$`)

func profileName(name string) bool {
	return linkedName.MatchString(name) && strings.Trim(name, ".") != ""
}

func leagueResult(v string) bool {
	return v == "S" || v == "N" || v == "U"
}

// A current checked search from authenticated Home is only an identity
// hint for the same mode. It does not imply consent to
// accept a search or change roles. The caller must authenticate the
// opponent profile afterwards. Do not persist the number or take it from UI.
func seekingHint(seeking []Seek, name, mode string) (int64, bool) {
	var selected *Seek
	for i := range seeking {
		s := &seeking[i]
		if !strings.EqualFold(s.Name, name) {
			continue
		}
		if selected != nil || s.Name != name || s.Player <= 0 || s.Player >= 1<<53 {
			return 0, false
		}
		selected = s
	}
	if selected == nil || !selected.Checked || selected.Mode != mode {
		return 0, true
	}
	if validateSeek(*selected, true) != nil {
		return 0, false
	}
	for i := range seeking {
		if &seeking[i] != selected && seeking[i].Player == selected.Player {
			return 0, false
		}
	}
	return selected.Player, true
}

// Resolve on every request. A player without a rated match may be absent
// from the table. Use HTML only if neither authenticated source has an ID.
func (c *Client) leaguePlayerID(ctx context.Context, token, name, mode string, seeking []Seek) (int64, error) {
	hint, unique := seekingHint(seeking, name, mode)
	if !unique {
		return 0, c.protocol("die Suche passt nicht eindeutig zum Gegner")
	}
	table, err := c.LeagueTable(ctx, token, mode)
	if err != nil {
		var api *APIError
		if !errors.As(err, &api) || api.Status != http.StatusNotFound {
			return 0, err
		}
	} else {
		if hint != 0 {
			for player, id := range table.byName {
				if (id == hint) != (player == name) || player != name && strings.EqualFold(player, name) {
					return 0, c.protocol("Suche und Ligatabelle widersprechen sich")
				}
			}
		}
		if id := table.playerID(name); id != 0 {
			return id, nil
		}
	}
	if hint != 0 {
		return hint, nil
	}
	return c.publicProfileHint(ctx, MatchRequest{Mode: mode, Opponent: name})
}

// LeagueProfile always selects visitor mode. Resolve the viewer and the
// rival afresh, even if a new database has reused a numeric player ID.
func (c *Client) LeagueProfile(ctx context.Context, token, account, name, mode string, page int) (*LeagueProfile, error) {
	return c.leagueProfile(ctx, token, account, name, mode, page, false, nil)
}

// LeagueRivals lets the portal select the authenticated visitor as rival.
// Never accept a player number from the desktop or guess the visitor on an own profile.
func (c *Client) LeagueRivals(ctx context.Context, token, account, name, mode string, page int) (*LeagueProfile, error) {
	return c.leagueProfile(ctx, token, account, name, mode, page, true, nil)
}

func (c *Client) leagueProfile(ctx context.Context, token, account, name, mode string, page int, rivals bool, pick *gameSelection) (*LeagueProfile, error) {
	if token == "" || strings.ContainsAny(token, " \t\r\n") || (mode != "bng" && mode != "roper") ||
		!profileName(account) || !profileName(name) || page < 0 || page > 1000000 ||
		(rivals || account != name) && strings.EqualFold(account, name) {
		return nil, c.protocol("ungültige Anfrage zum Ligaprofil")
	}
	const path = "/api/client/league/profile"
	q := url.Values{"mode": {mode}, "preview": {"1"}}
	var viewer, target int64
	if account != name {
		var me profileIdentity
		if err := c.callQuery(ctx, http.MethodGet, path, q, token, nil, &me); err != nil {
			return nil, err
		}
		if !me.matches(mode, account) {
			return nil, c.protocol("die Profilansicht gehört zu einer anderen Anmeldung")
		}
		viewer = me.Player.ID
		var err error
		target, err = c.leaguePlayerID(ctx, token, name, mode, nil)
		if err != nil {
			return nil, err
		}
		if target == viewer {
			return nil, c.protocol("die Spielerkennung ist nicht eindeutig")
		}
		q.Set("id", strconv.FormatInt(target, 10))
	}
	q.Set("page", strconv.Itoa(page))
	q.Set("tab", "matches")
	if rivals {
		q.Set("tab", "rivals")
	}
	var reply leagueProfileReply
	if err := c.callQuery(ctx, http.MethodGet, path, q, token, nil, &reply); err != nil {
		return nil, err
	}
	if !reply.matches(mode, name) || target != 0 && reply.Player.ID != target {
		return nil, c.protocol("das Ligaprofil passt nicht zur Auswahl")
	}
	profile, ok := reply.view(account, viewer, page)
	if !ok || rivals && !reply.asRivals(profile, viewer) {
		return nil, c.protocol("das Ligaprofil ist unvollständig oder widersprüchlich")
	}
	profile.Sections, ok = reply.checkedSections(func(row leaguePostReply, game string) string {
		return pick.markPost(token, account, viewer, profile, row, game)
	})
	if !ok {
		return nil, c.protocol("die öffentlichen Profilbeiträge sind widersprüchlich")
	}
	reply.linkGames(token, profile, pick)
	profile.Guestbook = reply.guestbook(token, account, viewer, page, rivals)
	profile.HonorChoices = profile.honorChoices(token, account, viewer, target)
	return profile, nil
}

// A portal may ignore an unknown tab and silently return the ordinary history.
// Check the complete page against the already verified visitor and the total
// in the head-to-head record before issuing any links for this view.
func (p leagueProfileReply) asRivals(profile *LeagueProfile, viewer int64) bool {
	cmp := profile.Comparison
	if viewer == 0 || cmp == nil || p.Comparison == nil || p.Comparison.Rival != viewer {
		return false
	}
	h := profile.History
	total := int64(cmp.Wins) + int64(cmp.Draws) + int64(cmp.Losses)
	remaining := total - int64(h.Page)*20
	if int64(len(h.Entries)) != min(remaining, 20) || h.More != (remaining > 20) {
		return false
	}
	var first struct {
		ID string
		At int64
	}
	if total == 0 {
		if string(p.Comparison.First) != "null" {
			return false
		}
	} else if json.Unmarshal(p.Comparison.First, &first) != nil || !idPattern.MatchString(first.ID) ||
		first.At < 1 || first.At > 8640000000000000 {
		return false
	}
	var visible LeagueRecord
	foundFirst := false
	for i, g := range h.Entries {
		raw := p.History.Entries[i]
		if !g.Rated || raw.Rival != viewer {
			return false
		}
		if raw.ID == first.ID {
			if g.At != first.At {
				return false
			}
			foundFirst = true
		}
		switch g.Result {
		case "S":
			visible.Wins++
		case "U":
			visible.Draws++
		case "N":
			visible.Losses++
		}
	}
	// Confirmation order and end-of-play timestamps can differ. Only a
	// complete, single-page history must contain the first meeting here.
	if visible.Wins > cmp.Wins || visible.Draws > cmp.Draws || visible.Losses > cmp.Losses ||
		total > 0 && h.Page == 0 && !h.More && !foundFirst {
		return false
	}
	profile.Rivals = true
	profile.FirstPlayedAt = first.At
	return true
}

func (p leagueProfileReply) view(account string, viewer int64, page int) (*LeagueProfile, bool) {
	s := p.Stats
	history, valid := p.checkedHistory(account, viewer, page)
	// Without an explicit display order, no optional profile blocks are public.
	if p.Champion == nil || p.Motto == nil || utf8.RuneCountInString(*p.Motto) > 64 || leagueControl.MatchString(*p.Motto) ||
		!leagueCounts(s.Wins, s.Draws, s.Losses, s.Activity) || s.Elo == nil || int64(*s.Elo) <= -(1<<53) || int64(*s.Elo) >= 1<<53 ||
		s.Form == nil || len(s.Form) > 5 || !valid {
		return nil, false
	}
	var rank int
	if string(s.Rank) != "null" && (json.Unmarshal(s.Rank, &rank) != nil || rank < 1 || int64(rank) >= 1<<53) || (rank == 1) != *p.Champion {
		return nil, false
	}
	switch p.Banner {
	case "coast", "dusk", "polar":
	default:
		return nil, false
	}
	switch p.Accent {
	case "honey", "mint", "rose", "blue":
	default:
		return nil, false
	}
	switch s.Level {
	case "Inaktiv", "Selten aktiv", "Gelegentlich aktiv", "Aktiv", "Sehr aktiv":
	default:
		return nil, false
	}
	games := int64(*s.Wins) + int64(*s.Draws) + int64(*s.Losses)
	if games >= 1<<53 || int64(*s.Activity) > games || (*s.Activity == 0) != (s.Level == "Inaktiv") ||
		int64(len(s.Form)) != min(games, 5) {
		return nil, false
	}
	recent := map[string]int{}
	for _, v := range s.Form {
		recent[v]++
		if !leagueResult(v) {
			return nil, false
		}
	}
	if recent["S"] > *s.Wins || recent["N"] > *s.Losses || recent["U"] > *s.Draws {
		return nil, false
	}
	out := &LeagueProfile{
		Mode: p.Mode, Name: p.Player.Name, Champion: *p.Champion, Motto: *p.Motto, Accent: p.Accent, Banner: p.Banner,
		Stats: LeagueStats{LeagueRecord: LeagueRecord{Wins: *s.Wins, Draws: *s.Draws, Losses: *s.Losses},
			Rank: rank, Elo: *s.Elo, Activity: *s.Activity, Level: s.Level, Form: s.Form},
		History: history,
	}
	for _, key := range p.Order {
		if key == "about" && p.Bio != nil {
			if utf8.RuneCountInString(*p.Bio) > 350 || leagueControl.MatchString(*p.Bio) {
				return nil, false
			}
			out.Bio = *p.Bio
		}
	}
	if cmp := p.Comparison; cmp != nil {
		if viewer == 0 || cmp.Rival != viewer || !leagueCounts(cmp.Wins, cmp.Draws, cmp.Losses) ||
			*cmp.Wins > *s.Wins || *cmp.Draws > *s.Draws || *cmp.Losses > *s.Losses {
			return nil, false
		}
		out.Comparison = &LeagueRecord{Wins: *cmp.Wins, Draws: *cmp.Draws, Losses: *cmp.Losses}
	} else if viewer != 0 {
		return nil, false
	}
	out.Shelf, valid = p.checkedShelf()
	if !valid {
		return nil, false
	}
	return out, true
}

// Both the public profile and the account's private title link must validate
// the same history page, including all rows after the selected one.
func (p leagueProfileReply) checkedHistory(account string, viewer int64, page int) (LeagueHistory, bool) {
	h := p.History
	if h.Entries == nil || h.Page == nil || *h.Page != page || h.More == nil ||
		len(h.Entries) > 20 || *h.More && len(h.Entries) != 20 || page > 0 && len(h.Entries) == 0 {
		return LeagueHistory{}, false
	}
	out := LeagueHistory{Page: page, More: *h.More, Entries: make([]LeagueGame, 0, len(h.Entries))}
	seen := map[string]bool{}
	for _, g := range h.Entries {
		if !idPattern.MatchString(g.ID) || seen[g.ID] || !profileName(g.Name) || strings.EqualFold(g.Name, p.Player.Name) ||
			g.Rival <= 0 || g.Rival >= 1<<53 || g.Rival == p.Player.ID ||
			viewer != 0 && (g.Rival == viewer) != (g.Name == account) || g.At < 1 || g.At > 8640000000000000 ||
			!leagueResult(g.Result) || !leagueScore.MatchString(g.Score) || g.Rated == nil || g.Title == nil || g.Cup == nil {
			return LeagueHistory{}, false
		}
		var cup string
		if string(g.Cup) != "null" && (json.Unmarshal(g.Cup, &cup) != nil || !idPattern.MatchString(cup)) {
			return LeagueHistory{}, false
		}
		seen[g.ID] = true
		out.Entries = append(out.Entries, LeagueGame{At: g.At, Name: g.Name, Score: g.Score, Result: g.Result, Rated: *g.Rated, Title: *g.Title, Cup: cup != ""})
	}
	return out, true
}
