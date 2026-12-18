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
	*t = Tournament(row.plain)
	t.Cup = cup
	return nil
}

func (a communityAnswer) readCup(r CommunityRequest, authenticated bool) bool {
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
