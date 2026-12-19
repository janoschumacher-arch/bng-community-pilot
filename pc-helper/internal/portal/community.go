package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// ReportAssignment is local to the Wails bridge. It is checked against both
// the original ledger entry and a fresh authorized match before assignment.
type ReportAssignment struct {
	ID         string `json:"id"`
	Game       string `json:"game"`
	Role       string `json:"role"`
	Host       string `json:"host"`
	Guest      string `json:"guest"`
	Winner     string `json:"winner"`
	Seconds    int    `json:"seconds"`
	CapturedAt string `json:"capturedAt"`
}

// CommunityRequest is the allowlisted desktop command format. It deliberately
// has no generic URL, token, access code, chat queue credential or lease.
type CommunityRequest struct {
	Design          *LeagueDesign     `json:"design,omitempty"` // Explicit local league-save command only.
	Slot1           string            `json:"slot1,omitempty"`  // Berlin wall clock, only for league-propose.
	Slot2           string            `json:"slot2,omitempty"`
	Ref             string            `json:"ref,omitempty"`             // Local session-bound selection. Never forward to the generic API.
	DecisionRef     string            `json:"decisionRef,omitempty"`     // Portal-issued permission for one bracket decision.
	AccountRevision uint64            `json:"accountRevision,omitempty"` // Local only, never sent by the generic client.
	AvatarAccount   string            `json:"avatarAccount,omitempty"`   // Local session binding only.
	Assignment      *ReportAssignment `json:"assignment,omitempty"`
	Action          string            `json:"action"`
	Name            string            `json:"name"`
	ID              string            `json:"id"`
	Mode            string            `json:"mode"`
	Server          string            `json:"server"`
	Room            string            `json:"room"`
	Host            bool              `json:"host"`
	Pair            int64             `json:"pair"`
	Winner          string            `json:"winner"`
	Seconds         int               `json:"seconds"`
	Score           string            `json:"score"`
	Scoring         string            `json:"scoring,omitempty"`
	BestOf          int               `json:"bestOf,omitempty"`
	Page            int               `json:"page"`
	Days            int               `json:"days,omitempty"`
	Rivals          bool              `json:"rivals,omitempty"` // Visitor's head-to-head view, local routing only.
	Text            string            `json:"text"`
}

type Standing struct {
	Nickname string `json:"nickname"`
	Mode     string `json:"mode"`
	Rating   int    `json:"rating"`
	Wins     int    `json:"wins"`
	Losses   int    `json:"losses"`
	Draws    int    `json:"draws"`
	Rank     int    `json:"rank"`
}

// Unlike personal history, public results carry no match identifier.
type PublicResult struct {
	Mode    string `json:"mode"`
	Guest   string `json:"guest"`
	Host    string `json:"host"`
	Winner  string `json:"winner"`
	Seconds int    `json:"seconds"`
	RatedAt int64  `json:"ratedAt"`
}

type LeagueRules struct {
	Mode  string `json:"mode"`
	Title string `json:"title"`
	Text  string `json:"text"`
	Note  string `json:"note"`
}

type HistoryItem struct {
	ID      string `json:"id"`
	Host    string `json:"host"`
	Guest   string `json:"guest"`
	Mode    string `json:"mode"`
	State   string `json:"state"`
	Winner  string `json:"winner"`
	Seconds int    `json:"seconds"`
	Created int64  `json:"created"`
}

type Profile struct {
	Name    string        `json:"name"`
	Host    bool          `json:"host"`
	Created int64         `json:"created"`
	Ratings []Standing    `json:"ratings"`
	History []HistoryItem `json:"history"`
	More    bool          `json:"more"`
}

type Pairing struct {
	ID              int64            `json:"id"`
	Round           int              `json:"round"`
	Position        int              `json:"position"`
	Guest           string           `json:"guest"`
	Host            string           `json:"host"`
	Winner          string           `json:"winner"`
	Score           string           `json:"score"`
	MatchID         string           `json:"matchId"`
	State           string           `json:"state"`
	Voided          bool             `json:"voided"`
	Draw            bool             `json:"draw,omitempty"`
	CompletedSeries *CompletedSeries `json:"completedSeries,omitempty"`
	SeriesState     string           `json:"seriesState,omitempty"`
	Annulled        bool             `json:"annulled,omitempty"`
	DecisionRef     string           `json:"decisionRef,omitempty"`
	Decide          bool             `json:"decide"`
	Reopen          bool             `json:"reopen"`
}

type Tournament struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Organizer string    `json:"organizer"`
	Mode      string    `json:"mode"`
	Server    string    `json:"server"`
	Room      string    `json:"room"`
	Started   bool      `json:"started"`
	Finished  bool      `json:"finished"`
	Count     int       `json:"count"`
	Winner    string    `json:"winner"`
	Actions   []string  `json:"actions"`
	Players   []string  `json:"players"`
	Pairs     []Pairing `json:"pairs"`
	Cup       *Cup      `json:"cup,omitempty"`
}

type RoomGame struct {
	Name      string `json:"name"`
	Protected bool   `json:"protected"`
}

type RoomLine struct {
	Name string `json:"name"`
	Text string `json:"text"`
	At   int64  `json:"at,omitempty"`
}

type WatchedRoom struct {
	Server   string     `json:"server"`
	Room     string     `json:"room"`
	Online   bool       `json:"online"`
	Observed int64      `json:"observed"`
	Players  int        `json:"players"`
	Games    []RoomGame `json:"games"`
	Chat     []RoomLine `json:"chat"`
	CanChat  bool       `json:"canChat"`
}

// TitleMatch identifies a single card in the current authenticated Home.
// As in Match, Opponent is the guest's name, regardless of the viewer.
type TitleMatch struct {
	ID         string `json:"id"`
	Game       string `json:"game"`
	Mode       string `json:"mode"`
	State      string `json:"state"`
	Role       string `json:"role"`
	Server     string `json:"server"`
	Room       string `json:"room"`
	Host       string `json:"host"`
	Opponent   string `json:"opponent"`
	AppPaired  bool   `json:"appPaired"`
	Tournament bool   `json:"tournament"`
}

// Only a single direct response to explicit registration or a pairing-code
// request may carry Code. Neither snapshots nor background events do.
type CommunityData struct {
	LeaguePosts       *LeaguePosts       `json:"leaguePosts,omitempty"`
	LeagueEditor      *LeagueEditor      `json:"leagueEditor,omitempty"`
	CanCancelPaired   bool               `json:"canCancelPaired,omitempty"`
	InterruptPlan     *InterruptPlan     `json:"interruptPlan,omitempty"`
	Interruption      *Interruption      `json:"interruption,omitempty"`
	PausedSeries      []PausedSeries     `json:"pausedSeries,omitzero"` // Keep [] for a successful empty read.
	ResumedSeries     *PausedSeries      `json:"resumedSeries,omitempty"`
	TitleSetup        *TitleSetup        `json:"titleSetup,omitempty"`
	TitleMatch        *TitleMatch        `json:"titleMatch,omitempty"`
	LeagueTable       *LeagueTable       `json:"leagueTable,omitempty"`
	LeagueProfile     *LeagueProfile     `json:"leagueProfile,omitempty"`
	LeagueRecords     *LeagueRecords     `json:"leagueRecords,omitempty"`
	LeaguePersonal    *LeaguePersonal    `json:"leaguePersonal,omitempty"`
	LeagueGame        *LeagueGameDetail  `json:"leagueGame,omitempty"`
	LeagueTitleResult *LeagueTitleResult `json:"leagueTitleResult,omitempty"`
	Series            *SeriesView        `json:"series,omitempty"`
	OpenSeries        []SeriesView       `json:"openSeries,omitempty"`
	OpenCupSeries     []CupSeriesView    `json:"openCupSeries,omitempty"`
	PreviousRound     bool               `json:"previousRound,omitempty"`
	NextRoundReady    bool               `json:"nextRoundReady,omitempty"`
	LastRoundRematch  bool               `json:"lastRoundRematch,omitempty"`
	Version           int                `json:"communityApi"`
	Action            string             `json:"action"`
	ID                string             `json:"id,omitempty"`
	Code              string             `json:"code,omitempty"`
	Profile           *Profile           `json:"profile,omitempty"`
	Players           []Standing         `json:"players,omitempty"`
	Rules             *LeagueRules       `json:"rules,omitempty"`
	Latest            []PublicResult     `json:"latest,omitempty"`
	Tournaments       []Tournament       `json:"tournaments,omitempty"`
	CupSetup          *CupSetup          `json:"cupSetup,omitempty"`
	Cup               *Cup               `json:"cup,omitempty"`
	More              bool               `json:"more"`
	Tournament        *Tournament        `json:"tournament,omitempty"`
	TournamentID      string             `json:"tournamentId,omitempty"`
	Match             *Match             `json:"match,omitempty"`
	CanEnd            bool               `json:"canEnd"`
	Manual            bool               `json:"manual"`
	Rooms             []WatchedRoom      `json:"rooms,omitempty"`
}

func (r CommunityRequest) Public() bool {
	switch r.Action {
	case "capabilities", "register", "profile", "rooms", "ladder", "tournaments", "tournament":
		return true
	}
	return false
}

func (r CommunityRequest) Valid() bool {
	if r.DecisionRef != "" && !r.validDecisionRef() {
		return false
	}
	if r.Design != nil || r.Rivals || r.Action != "create-cup" && (r.Scoring != "" || r.BestOf != 0) {
		return false
	}
	if r.Slot1 != "" || r.Slot2 != "" || r.Ref != "" || r.Days != 0 || r.AccountRevision != 0 || r.AvatarAccount != "" || r.Assignment != nil || r.Page < 0 || r.Page > 1000000 {
		return false
	}
	switch r.Action {
	case "capabilities", "rooms", "tournaments", "logout", "logout-others", "settings":
		return true
	case "profile":
		return profileName(r.Name)
	case "register":
		return r.Name != ""
	case "chat":
		return r.Text != "" && r.Server != "" && r.Room != ""
	case "ladder":
		return r.Mode == "bng" || r.Mode == "roper"
	case "create":
		return r.Name != "" && r.Server != "" && r.Room != "" && (r.Mode == "bng" || r.Mode == "roper")
	case "create-cup":
		return r.validCup()
	case "match", "pair-code", "end", "tournament", "start", "leave", "join", "withdraw":
		return idPattern.MatchString(r.ID)
	case "reopen":
		return idPattern.MatchString(r.ID) && r.Pair > 0
	case "winner":
		return idPattern.MatchString(r.ID) && r.Pair > 0 && (r.Winner == "guest" || r.Winner == "host")
	}
	return false
}

var accessPattern = regexp.MustCompile("^[A-Za-z0-9_-]{43}$")
var pairPattern = regexp.MustCompile("^[A-F0-9]{10}$")

func (c *Client) Community(ctx context.Context, token string, r CommunityRequest) (CommunityData, error) {
	var d CommunityData
	if !r.Valid() || (!r.Public() && token == "") {
		return d, errors.New("Die Anfrage an das Portal ist ungültig.")
	}
	if r.Action == "ladder" {
		// Older portals omit rank entirely. Open Ladder explicitly sends null
		// for unranked players and may leave the champion's place vacant.
		type ladderPlayer struct {
			Standing
			Position json.RawMessage `json:"rank"`
		}
		var answer struct {
			Mode    string         `json:"mode"`
			Players []ladderPlayer `json:"players"`
			Rules   *LeagueRules   `json:"rules"`
			Latest  []PublicResult `json:"latest"`
		}
		if err := c.callQuery(ctx, http.MethodGet, "/api/ladder", url.Values{"mode": {r.Mode}}, "", nil, &answer); err != nil {
			return d, err
		}
		if answer.Mode != r.Mode || answer.Players == nil || len(answer.Latest) > 25 {
			return d, c.protocol("ungültige Rangliste")
		}
		if rules := answer.Rules; rules != nil && (rules.Mode != r.Mode || rules.Title == "" || rules.Text == "" || rules.Note == "") {
			return d, c.protocol("ungültige Spielregeln")
		}
		hasRanks := len(answer.Players) > 0 && answer.Players[0].Position != nil
		// Open Ladder aggregates all confirmed rounds of a series, including
		// draws. Only a legacy single round is capped at 24 hours.
		for _, m := range answer.Latest {
			if m.Mode != r.Mode || m.Guest == "" || m.Host == "" || m.Guest == m.Host ||
				(m.Winner != "pc" && m.Winner != "android" && m.Winner != "draw") ||
				m.Seconds < 0 || int64(m.Seconds) >= 1<<53 || (!hasRanks && m.Seconds > 86400) || m.RatedAt <= 0 || m.RatedAt > 8640000000000000 {
				return d, c.protocol("ungültiges Ranglistenergebnis")
			}
		}
		players := make([]Standing, 0, len(answer.Players))
		for i, row := range answer.Players {
			player := row.Standing
			if player.Nickname == "" {
				return d, c.protocol("Spielername fehlt")
			}
			if (row.Position != nil) != hasRanks {
				return d, c.protocol("unvollständige Rangangaben")
			}
			if !hasRanks {
				player.Rank = i + 1
			} else {
				// null and zero both mean unranked. Ranked entries are ordered
				// before them, with strictly increasing, possibly noncontiguous ranks.
				if json.Unmarshal(row.Position, &player.Rank) != nil || player.Rank < 0 || int64(player.Rank) >= 1<<53 {
					return d, c.protocol("ungültige Rangangabe")
				}
				if i > 0 && player.Rank > 0 && (players[i-1].Rank == 0 || players[i-1].Rank >= player.Rank) {
					return d, c.protocol("ungültige Rangfolge")
				}
			}
			player.Mode = r.Mode
			players = append(players, player)
		}
		return CommunityData{Action: "ladder", Version: 1, Players: players, Rules: answer.Rules, Latest: answer.Latest}, nil
	}
	if r.Action == "register" || r.Action == "capabilities" {
		token = ""
	}
	var body any = r
	if r.Action == "create-cup" {
		body = r.cupBody()
	} else if r.DecisionRef != "" {
		body = r.decisionBody()
	}
	answer := communityAnswer{CommunityData: &d}
	if err := c.call(ctx, http.MethodPost, "/api/client/community", token, body, &answer); err != nil {
		// Older servers either require a session before dispatching unknown
		// /api/client POSTs or answer 404. This probe never sends a token.
		var api *APIError
		if r.Action == "capabilities" && errors.As(err, &api) &&
			(api.Status == http.StatusUnauthorized || api.Status == http.StatusNotFound) {
			return CommunityData{Action: r.Action}, nil
		}
		return CommunityData{}, err
	}
	valid := true
	switch r.Action {
	case "register":
		valid = accessPattern.MatchString(d.Code)
	case "pair-code":
		valid = pairPattern.MatchString(d.Code)
	case "match":
		valid = d.Match != nil && d.Match.ID == r.ID && validateHomeMatch(*d.Match) == nil &&
			(d.TournamentID == "" || idPattern.MatchString(d.TournamentID))
	case "create":
		valid = idPattern.MatchString(d.ID)
	case "create-cup":
		valid = idPattern.MatchString(d.ID)
	case "tournament":
		valid = d.Tournament != nil && d.Tournament.ID == r.ID && d.Tournament.Pairs != nil && d.Tournament.Players != nil
	case "tournaments":
		valid = d.Tournaments != nil
	case "profile":
		// The portal looks up ASCII names case-insensitively and returns the registered spelling.
		valid = d.Profile != nil && profileName(d.Profile.Name) && strings.EqualFold(d.Profile.Name, r.Name) &&
			d.Profile.Ratings != nil && d.Profile.History != nil
	case "rooms":
		valid = d.Rooms != nil
	}
	if !valid || d.Action != r.Action || d.Version != 1 || (d.Code != "" && r.Action != "register" && r.Action != "pair-code") ||
		!answer.readCup(r, token != "") {
		return CommunityData{}, c.protocol("ungültige Community-Antwort")
	}
	if r.Action == "tournament" {
		// The public bracket never needs a second, private match object.
		return CommunityData{Version: d.Version, Action: d.Action, Tournament: d.Tournament}, nil
	}
	d.Tournament = nil
	for i := range d.Tournaments {
		d.Tournaments[i].Pairs = nil // Lists never carry personal bracket permissions.
	}
	d.LeaguePosts, d.LeagueEditor = nil, nil
	d.LeagueTable, d.LeagueProfile, d.LeagueRecords, d.LeaguePersonal, d.LeagueGame = nil, nil, nil, nil, nil
	d.TitleSetup, d.TitleMatch, d.Series, d.LeagueTitleResult = nil, nil, nil, nil
	d.OpenSeries, d.OpenCupSeries, d.PausedSeries, d.ResumedSeries = nil, nil, nil, nil
	d.InterruptPlan, d.Interruption = nil, nil
	d.CanCancelPaired, d.LastRoundRematch, d.PreviousRound, d.NextRoundReady = false, false, false, false
	return d, nil
}

func (c *Client) WithdrawWaiting(ctx context.Context, token, id, lease string) error {
	if token == "" || !idPattern.MatchString(id) || !idPattern.MatchString(lease) {
		return errors.New("Keine aktuelle Wartemeldung.")
	}
	var status struct {
		Action  string `json:"action"`
		Version int    `json:"communityApi"`
	}
	body := map[string]string{"action": "withdraw-waiting", "id": id, "lease": lease}
	if err := c.call(ctx, http.MethodPost, "/api/client/community", token, body, &status); err != nil {
		return err
	}
	if status.Version != 1 || status.Action != "withdraw-waiting" {
		return c.protocol("Rückzug nicht bestätigt")
	}
	return nil
}
