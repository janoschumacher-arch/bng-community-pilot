package portal

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// Cup is present only when the portal explicitly reports both settings.
// An older tournament without settings must not look like an unrated cup.
type Cup struct {
	Rated  bool `json:"rated"`
	BestOf int  `json:"bestOf"`
}

type CupSetup struct {
	Player  string   `json:"player"`
	CanRate bool     `json:"canRate"`
	Modes   []string `json:"modes"`
	Formats []int    `json:"formats"`
}

var cupName = regexp.MustCompile(`^[\p{L}\p{N} .,!#()&'’:+/–-]{1,40}$`)

// AllowsRivals keeps the bridge and controller aligned. Only operations
// scoped to a profile can be performed from the head-to-head view.
func (r CommunityRequest) AllowsRivals() bool {
	switch r.Action {
	case "league-profile", "league-game", "league-game-match", "league-game-report", "league-guest", "league-guest-edit", "league-guest-delete", "league-nominate":
		return true
	}
	return false
}

// The desktop bridge decodes JSON into the shared command type. Check field
// presence here too, before an empty, null or unknown extra field is lost.
func (r *CommunityRequest) UnmarshalJSON(data []byte) error {
	type plain CommunityRequest
	var req plain
	if err := json.Unmarshal(data, &req); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for key := range fields {
		if (CommunityRequest(req).TargetsReport() || req.Action == "league-game-match") && (string(fields[key]) == "null" || !CommunityRequest(req).selectedGameField(key)) {
			return ErrProtocol
		}
		if strings.EqualFold(key, "decisionRef") && (key != "decisionRef" || string(fields[key]) == "null" || !CommunityRequest(req).validDecisionRef()) {
			return ErrProtocol
		}
		if strings.EqualFold(key, "seriesState") || strings.EqualFold(key, "annulled") || strings.EqualFold(key, "completedSeries") {
			return ErrProtocol // Only the portal can supply these pairing facts.
		}
		if strings.EqualFold(key, "rivals") {
			if key != "rivals" || !CommunityRequest(req).AllowsRivals() ||
				string(fields[key]) == "null" {
				return ErrProtocol
			}
		}
		if req.Action == "league-nominate" {
			switch key {
			case "action", "name", "mode", "page", "rivals", "ref", "text", "accountRevision":
				if string(fields[key]) == "null" {
					return ErrProtocol
				}
			default:
				return ErrProtocol
			}
		}
		if req.Action == "create-cup" {
			switch key {
			case "action", "name", "mode", "server", "room", "scoring", "bestOf", "accountRevision":
			default:
				return ErrProtocol
			}
		} else if strings.EqualFold(key, "scoring") || strings.EqualFold(key, "bestOf") {
			return ErrProtocol
		}
	}
	*r = CommunityRequest(req)
	return nil
}

func (r CommunityRequest) validCup() bool {
	want := CommunityRequest{Action: "create-cup", Name: r.Name, Mode: r.Mode, Server: r.Server,
		Room: r.Room, Scoring: r.Scoring, BestOf: r.BestOf}
	return r == want && (r.Mode == "bng" || r.Mode == "roper") &&
		(r.Scoring == "community" || r.Scoring == "rated") && (r.BestOf == 1 || r.BestOf == 3) &&
		cupName.MatchString(r.Name) && strings.TrimSpace(r.Name) == r.Name &&
		serverTexts[r.Server] != "" && linkedRoom.MatchString(r.Room) && strings.TrimSpace(r.Room) == r.Room
}

func (r CommunityRequest) cupBody() map[string]any {
	return map[string]any{"action": r.Action, "name": r.Name, "mode": r.Mode, "server": r.Server,
		"room": r.Room, "scoring": r.Scoring, "bestOf": r.BestOf}
}

func (r CommunityRequest) validDecisionRef() bool {
	return (r.Action == "winner" || r.Action == "reopen") && gameRef.MatchString(r.DecisionRef)
}

// The proof binds this decision to one occurrence of the pairing. Never
// copy the local revision or the unrelated league selection into this POST.
func (r CommunityRequest) decisionBody() map[string]any {
	body := map[string]any{"action": r.Action, "id": r.ID, "pair": r.Pair, "decisionRef": r.DecisionRef}
	if r.Action == "winner" {
		body["winner"], body["score"] = r.Winner, r.Score
	}
	return body
}

// Raw fields distinguish an absent extension on an older portal from an
// incomplete object or explicit null on a portal that claims support.
type communityAnswer struct {
	*CommunityData
	Cup      json.RawMessage `json:"cup"`
	CupSetup json.RawMessage `json:"cupSetup"`
}

func parseCup(data json.RawMessage) (*Cup, error) {
	if data == nil {
		return nil, nil
	}
	var wire struct {
		Rated  *bool `json:"rated"`
		BestOf int   `json:"bestOf"`
	}
	if json.Unmarshal(data, &wire) != nil || wire.Rated == nil || wire.BestOf != 1 && wire.BestOf != 3 {
		return nil, ErrProtocol
	}
	return &Cup{Rated: *wire.Rated, BestOf: wire.BestOf}, nil
}

// Older portals omit these extensions. Never turn a malformed lock into a
// legacy permission, or infer annulment from a spectator's empty match ID.
func (p *Pairing) UnmarshalJSON(data []byte) error {
	type plain Pairing
	var wire struct {
		plain
		CompletedSeries json.RawMessage `json:"completedSeries"`
		SeriesState     json.RawMessage `json:"seriesState"`
		Annulled        json.RawMessage `json:"annulled"`
		DecisionRef     json.RawMessage `json:"decisionRef"`
		State           *string         `json:"state"`
		MatchID         *string         `json:"matchId"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	row := Pairing(wire.plain)
	if wire.State != nil {
		row.State = *wire.State
	}
	if wire.MatchID != nil {
		row.MatchID = *wire.MatchID
	}
	if wire.CompletedSeries != nil {
		s, err := parseCompletedSeries(wire.CompletedSeries)
		if err != nil || wire.SeriesState != nil || wire.Annulled != nil || !s.matches(row) {
			return ErrProtocol
		}
		row.CompletedSeries = s
	}
	if wire.SeriesState != nil {
		if json.Unmarshal(wire.SeriesState, &row.SeriesState) != nil ||
			(row.SeriesState != "open" && row.SeriesState != "review") {
			return ErrProtocol
		}
		row.Decide, row.Reopen = false, false
	}
	if wire.Annulled != nil {
		if string(wire.Annulled) != "true" || wire.State == nil || wire.MatchID == nil ||
			row.SeriesState != "" || row.State != "" ||
			row.MatchID != "" || row.Winner != "" || row.Score != "" || row.Draw || row.Voided ||
			row.Guest == "" || row.Host == "" || row.Guest == row.Host {
			return ErrProtocol
		}
		row.Annulled = true
	}
	row.Reopen = row.Reopen && row.Decide && (row.Annulled || row.State == "expired" || row.State == "cancelled")
	if wire.DecisionRef != nil {
		if json.Unmarshal(wire.DecisionRef, &row.DecisionRef) != nil || !gameRef.MatchString(row.DecisionRef) {
			return ErrProtocol
		}
		if !row.Decide {
			row.DecisionRef = ""
		}
	}
	*p = row
	return nil
}

func (t *Tournament) UnmarshalJSON(data []byte) error {
	type plain Tournament
	var row struct {
		plain
		Cup json.RawMessage `json:"cup"`
	}
	if err := json.Unmarshal(data, &row); err != nil {
		return err
	}
	cup, err := parseCup(row.Cup)
	if err != nil {
		return err
	}
	row.plain.Cup = cup
	if !Tournament(row.plain).validCompletedSeries() {
		return ErrProtocol
	}
	// A revoked earlier result leaves a decided card in the bracket. Only
	// the unique, detached final can be offered for a new match.
	for i, pair := range row.Pairs {
		if !pair.Annulled {
			continue
		}
		if !row.Started || row.Finished || row.Winner != "" || pair.Round < 0 || pair.Position != 0 {
			return ErrProtocol
		}
		for j, other := range row.Pairs {
			if i != j && other.Round >= pair.Round {
				return ErrProtocol
			}
		}
	}
	*t = Tournament(row.plain)
	return nil
}

func (a communityAnswer) readCup(r CommunityRequest, authenticated bool) bool {
	if r.Action == "tournament" && !authenticated {
		for i := range a.Tournament.Pairs {
			pair := &a.Tournament.Pairs[i]
			if pair.DecisionRef != "" {
				return false
			}
			pair.MatchID = ""
			pair.Decide, pair.Reopen = false, false
		}
	}
	if r.Action == "create-cup" {
		cup, err := parseCup(a.Cup)
		if err != nil || cup == nil || cup.Rated != (r.Scoring == "rated") || cup.BestOf != r.BestOf {
			return false
		}
		a.CommunityData.Cup = cup
	} else if a.Cup != nil {
		return false
	}
	if a.CupSetup == nil {
		return true
	}
	var wire struct {
		CupSetup
		CanRate *bool `json:"canRate"`
	}
	if r.Action != "tournaments" || !authenticated || json.Unmarshal(a.CupSetup, &wire) != nil ||
		wire.CanRate == nil || !profileName(wire.Player) || !slices.Equal(wire.Formats, []int{3, 1}) ||
		len(wire.Modes) == 0 || len(wire.Modes) > 2 || len(wire.Modes) == 2 && wire.Modes[0] == wire.Modes[1] {
		return false
	}
	for _, mode := range wire.Modes {
		if mode != "bng" && mode != "roper" {
			return false
		}
	}
	wire.CupSetup.CanRate = *wire.CanRate
	a.CommunityData.CupSetup = &wire.CupSetup
	return true
}
