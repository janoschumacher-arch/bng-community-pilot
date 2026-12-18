package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

// LeaguePersonal exposes only opaque references to current choices.
// Profile editing data and internal league identifiers stay private.
type LeaguePersonal struct {
	Mode     string               `json:"mode"`
	Name     string               `json:"name"`
	Champion bool                 `json:"champion"`
	Goals    []LeaguePersonalGoal `json:"goals"`
	ClearRef string               `json:"clearRef,omitempty"`
	Title    LeaguePersonalTitle  `json:"title"`
}

type LeaguePersonalGoal struct {
	Mode     string `json:"mode"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Selected bool   `json:"selected"`
	Ref      string `json:"ref"`
}

type LeaguePersonalTitle struct {
	Phase             string `json:"phase"`
	CanApply          bool   `json:"canApply"`
	Status            string `json:"status"`
	Eligible          bool   `json:"eligible"`
	Regular           bool   `json:"regular"`
	Activity          int    `json:"activity"`
	Opponents         int    `json:"opponents"`
	Rank              int    `json:"rank"`
	RequiredGames     int    `json:"requiredGames"`
	RequiredOpponents int    `json:"requiredOpponents"`
	Count             int    `json:"count"`
	Reserved          int    `json:"reserved"`
	Opening           int64  `json:"opening"`
	Until             int64  `json:"until"`
	ProtectedUntil    int64  `json:"protectedUntil"`
	DefenseDue        int64  `json:"defenseDue"`
	DefensePaused     bool   `json:"defensePaused"`
	UnderReview       bool   `json:"underReview"`
	VacationUntil     int64  `json:"vacationUntil"`
	Expires           int64  `json:"expires"`
	IsReserved        bool   `json:"isReserved"`
	Alternate         bool   `json:"alternate"`
	Qualifying        bool   `json:"qualifying"`
	Participant       bool   `json:"participant"`
	ApplyRef          string `json:"applyRef,omitempty"`
	PassRef           string `json:"passRef,omitempty"`
	WithdrawRef       string `json:"withdrawRef,omitempty"`
	ReleaseRef        string `json:"releaseRef,omitempty"`
	ResultRef         string `json:"resultRef,omitempty"`

	Appointment *LeagueAppointment `json:"appointment,omitempty"`
}

type personalGoalReply struct {
	Key, Mode, Title, Detail string
	Target                   int64
}

type personalProfileReply struct {
	// Optional history is not a prerequisite for using personal goals or schedules.
	History, Reigns json.RawMessage
	Mode            string
	Player          struct {
		ID   int64
		Name string
	}
	Champion *bool
	Stats    struct {
		Rank     json.RawMessage
		Activity *int
	}
	Private struct {
		Revision *int64
		Eligible *bool
		Goal     json.RawMessage
		Goals    []personalGoalReply
	}
}

// Retain the private source only for the duration of one command.
type personalSnapshot struct {
	profile  personalProfileReply
	view     LeaguePersonal
	rank     int
	race     string
	holder   int64
	schedule *scheduleIdentity
	absence  *absenceSelection
	series   string
	result   *titleResultSelection
}

type personalTitleReply struct {
	Mode, Phase, Race          string
	Pair, Appointment, Cases   json.RawMessage
	Champion                   json.RawMessage
	Count, Reserved            *int
	Opening, Until             *int64
	ProtectedUntil, DefenseDue int64
	DefensePaused, UnderReview *bool
	Threshold                  struct{ Games, Opponents *int }
	Own                        struct {
		IsChampion, CanApply, Eligible        *bool
		Activity, Opponents                   *int
		Rank                                  json.RawMessage
		Regular                               bool
		Status                                json.RawMessage
		VacationUntil, Expires                int64
		Reserved, Alternate, Qualifying       *bool
		Available, Allowed                    *bool
		ReturningTitle, WaitingForReturn      *bool
		Banned, ProtectedUntil, ReservedUntil *int64
		Zone                                  string
	}
}

// LeaguePersonal never accepts a player ID or requests another profile.
// The same bearer authorizes both reads. Do not combine conflicting replies
// when a result or a change of title falls between them.
func (c *Client) LeaguePersonal(ctx context.Context, token, account, mode string) (*LeaguePersonal, error) {
	s, err := c.readPersonal(ctx, token, account, mode)
	if err != nil {
		return nil, err
	}
	return &s.view, nil
}

func (c *Client) readPersonalProfile(ctx context.Context, token, account, mode string) (*personalSnapshot, error) {
	if token == "" || strings.ContainsAny(token, " \t\r\n") || !profileName(account) || (mode != "bng" && mode != "roper") {
		return nil, c.protocol("ungültige Anfrage zur eigenen Liga")
	}
	query := url.Values{"mode": {mode}}
	var profile personalProfileReply
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/profile", query, token, nil, &profile); err != nil {
		return nil, err
	}
	rank, valid := personalNumber(profile.Stats.Rank)
	if profile.Mode != mode || profile.Player.Name != account || profile.Player.ID <= 0 || profile.Player.ID >= 1<<53 ||
		!valid || int64(int(rank)) != rank || profile.Champion == nil || *profile.Champion != (rank == 1) ||
		!leagueCounts(profile.Stats.Activity) || profile.Private.Eligible == nil ||
		profile.Private.Revision == nil || *profile.Private.Revision < 0 || *profile.Private.Revision >= 1<<53 {
		return nil, c.protocol("das eigene Ligaprofil passt nicht zur Anmeldung")
	}
	goals, ok := profile.goals()
	if !ok {
		return nil, c.protocol("die persönlichen Ziele sind unvollständig oder widersprüchlich")
	}
	s := &personalSnapshot{profile: profile, rank: int(rank),
		view: LeaguePersonal{Mode: mode, Name: account, Champion: *profile.Champion, Goals: goals}}
	if !s.linkGoals(token) {
		return nil, c.protocol("die persönlichen Ziele sind nicht eindeutig")
	}
	return s, nil
}

func (c *Client) readPersonal(ctx context.Context, token, account, mode string) (*personalSnapshot, error) {
	s, err := c.readPersonalProfile(ctx, token, account, mode)
	if err != nil {
		return nil, err
	}
	query := url.Values{"mode": {mode}}
	var plan personalTitleReply
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/title", query, token, nil, &plan); err != nil {
		return nil, err
	}
	title, ok := plan.view(s.profile, s.rank)
	if !ok {
		return nil, c.protocol("der Titelstand ist unvollständig oder widerspricht dem eigenen Ligaprofil")
	}
	s.view.Title = title
	plan.linkTitle(s, token)
	plan.linkSchedule(s, token)
	plan.linkResult(s, token)
	return s, nil
}

// A missing field is ambiguous. Both applications use explicit null for an
// unranked player or a vacant title, and a positive number otherwise.
func personalNumber(raw json.RawMessage) (int64, bool) {
	if string(raw) == "null" {
		return 0, true
	}
	var n int64
	if json.Unmarshal(raw, &n) != nil || n <= 0 || n >= 1<<53 {
		return 0, false
	}
	return n, true
}

func (p personalProfileReply) goals() ([]LeaguePersonalGoal, bool) {
	if p.Private.Goals == nil {
		return nil, false
	}
	var selected personalGoalReply
	if string(p.Private.Goal) != "null" && (json.Unmarshal(p.Private.Goal, &selected) != nil || selected.Key == "") {
		return nil, false
	}
	display := func(s string) bool {
		return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 160 &&
			!leagueControl.MatchString(s) && !strings.ContainsAny(s, "\t\r\n")
	}
	seen := make(map[string]bool)
	goals := make([]LeaguePersonalGoal, 0, len(p.Private.Goals))
	for _, g := range p.Private.Goals {
		// A key can contain the numeric ID of a rival. Only use it to
		// identify the exact goal, including its current threshold.
		if !g.validFor(p.Mode, p.Player.ID) || seen[g.Key] || !display(g.Title) || !display(g.Detail) {
			return nil, false
		}
		seen[g.Key] = true
		chosen := g.Key == selected.Key
		if chosen && g != selected {
			return nil, false
		}
		goals = append(goals, LeaguePersonalGoal{Mode: g.Mode, Title: g.Title, Detail: g.Detail, Selected: chosen})
	}
	return goals, selected.Key == "" || seen[selected.Key]
}

func (p personalTitleReply) view(profile personalProfileReply, rank int) (LeaguePersonalTitle, bool) {
	o, t := p.Own, p.Threshold
	champion, validHolder := personalNumber(p.Champion)
	position, validRank := personalNumber(o.Rank)
	if p.Mode != profile.Mode || !validRank || position != int64(rank) || !validHolder ||
		o.IsChampion == nil || *o.IsChampion != *profile.Champion || *o.IsChampion != (champion == profile.Player.ID) ||
		o.Eligible == nil || *o.Eligible != *profile.Private.Eligible || o.CanApply == nil ||
		p.DefensePaused == nil || p.UnderReview == nil || p.Opening == nil || p.Until == nil ||
		!leagueCounts(o.Activity, o.Opponents, t.Games, t.Opponents, p.Count, p.Reserved) ||
		*o.Activity != *profile.Stats.Activity || *o.Opponents > *o.Activity || (*o.Opponents == 0) != (*o.Activity == 0) ||
		*t.Opponents == 0 || *t.Games < *t.Opponents || *p.Reserved > 2 ||
		*o.Eligible && (*o.Activity < *t.Games || *o.Opponents < *t.Opponents) ||
		o.Regular && (!*o.Eligible || *o.IsChampion || o.VacationUntil != 0) {
		return LeaguePersonalTitle{}, false
	}
	for _, ms := range []int64{*p.Opening, *p.Until, p.ProtectedUntil, p.DefenseDue, o.VacationUntil, o.Expires} {
		if ms < 0 || ms > 8640000000000000 {
			return LeaguePersonalTitle{}, false
		}
	}
	switch p.Phase {
	case "opening", "signup", "vacancy", "priority", "idle", "assigned":
	default:
		return LeaguePersonalTitle{}, false
	}
	var status string
	if o.Status != nil && json.Unmarshal(o.Status, &status) != nil {
		return LeaguePersonalTitle{}, false
	}
	switch status {
	case "", "yes", "waiting", "pass":
	default:
		return LeaguePersonalTitle{}, false
	}
	// An opening can admit an unranked player with zero games. Only the
	// portal decides whether an application is possible, including deadlines.
	if champion == 0 && (p.ProtectedUntil != 0 || p.DefenseDue != 0 || *p.DefensePaused) ||
		status == "yes" && *p.Count == 0 ||
		*o.CanApply && (*o.IsChampion || *p.UnderReview || p.Phase == "assigned" ||
			status == "yes" || status == "pass" || o.VacationUntil != 0) {
		return LeaguePersonalTitle{}, false
	}
	return LeaguePersonalTitle{
		Phase: p.Phase, CanApply: *o.CanApply, Status: status, Eligible: *o.Eligible, Regular: o.Regular,
		Activity: *o.Activity, Opponents: *o.Opponents, Rank: rank, RequiredGames: *t.Games, RequiredOpponents: *t.Opponents,
		Count: *p.Count, Reserved: *p.Reserved, Opening: *p.Opening, Until: *p.Until, ProtectedUntil: p.ProtectedUntil,
		DefenseDue: p.DefenseDue, DefensePaused: *p.DefensePaused, UnderReview: *p.UnderReview,
		VacationUntil: o.VacationUntil, Expires: o.Expires,
	}, true
}
