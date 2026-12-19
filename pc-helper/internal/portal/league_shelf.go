package portal

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// A public trophy never exposes the portal's internal player, match, cup or
// award identifiers. Only the private editor can issue a selection reference.
type LeagueShelf struct {
	Items  []LeagueAward      `json:"items"`
	Pins   []LeagueAward      `json:"pins"`
	Reigns []LeagueShelfReign `json:"reigns"`
}

type LeagueAward struct {
	Mode      string             `json:"mode"`
	Family    string             `json:"family"`
	Kind      string             `json:"kind"`
	Title     string             `json:"title"`
	Detail    string             `json:"detail"`
	At        int64              `json:"at"`
	Tier      int                `json:"tier,omitempty"`
	Level     string             `json:"level,omitempty"`
	Frequency string             `json:"frequency,omitempty"`
	FirstAt   int64              `json:"firstAt,omitempty"`
	Balance   []int              `json:"balance,omitempty"`
	Stages    []LeagueAwardStage `json:"stages,omitempty"`
}

type LeagueAwardStage struct {
	At      int64  `json:"at"`
	Value   string `json:"value"`
	Tier    int    `json:"tier,omitempty"`
	Balance []int  `json:"balance,omitempty"`
}

type LeagueShelfReign struct {
	Start    int64 `json:"start"`
	End      int64 `json:"end,omitempty"`
	Defenses int   `json:"defenses"`
}

type LeaguePinChoice struct {
	LeagueAward
	Ref  string `json:"ref"`
	Slot int    `json:"slot,omitempty"`
}

// Keep the source and version of each milestone inside Go. A correction can
// change those fields even when the title and key remain the same.
type leagueAwardReply struct {
	Key, Mode, Family, Kind, Title, Detail, Level, Frequency string
	Game, GameMode, Cup                                      string
	Version                                                  json.RawMessage
	Peer, At                                                 int64
	Tier                                                     int
	First                                                    *struct {
		At   int64
		Game string
	}
	Balance []*int
	Stages  []struct {
		At             int64
		Game           string
		Version, Value json.RawMessage
		Tier           int
		Balance        []*int
	}
}

const shelfLimit = 4096
const shelfMaxDate = 8640000000000000

func (a leagueAwardReply) validKey() bool {
	mode := a.Mode == "bng" || a.Mode == "roper"
	switch a.Family {
	case "honor":
		value, ok := strings.CutPrefix(a.Key, "honor:")
		id, err := strconv.ParseInt(value, 10, 64)
		return ok && err == nil && id > 0 && id < 1<<53 && value == strconv.FormatInt(id, 10) &&
			a.Mode == "both" && (a.Kind == "writer" || a.Kind == "host" || a.Kind == "pioneer")
	case "cup":
		return mode && a.Kind == "cup" && idPattern.MatchString(a.Cup) && a.Key == "cup:"+a.Cup
	case "badge":
		switch a.Kind {
		case "both":
			return a.Mode == "both" && a.Key == "both"
		case "pair":
			return mode && a.Peer > 0 && a.Peer < 1<<53 && a.Key == a.Mode+":pair:"+strconv.FormatInt(a.Peer, 10)
		case "start", "win", "games", "field", "again", "comeback", "run", "giant", "champion", "defense":
			return mode && a.Key == a.Mode+":"+a.Kind
		}
	case "record":
		switch a.Kind {
		case "rivals", "wins", "unbeaten", "elo", "jump", "upsets", "gap", "rank", "days":
			return mode && a.Key == a.Mode+":record:"+a.Kind
		}
	}
	return false
}

func shelfText(value string, limit int) bool {
	text, valid := designText(value, limit)
	return valid && text != "" && text == value
}

func shelfBalance(values []*int) ([]int, bool) {
	if values == nil {
		return nil, true
	}
	if len(values) != 3 || !leagueCounts(values...) {
		return nil, false
	}
	return []int{*values[0], *values[1], *values[2]}, true
}

func (a leagueAwardReply) award() (LeagueAward, bool) {
	var empty LeagueAward
	if !a.validKey() || !shelfText(a.Title, 240) || !shelfText(a.Detail, 300) ||
		a.At <= 0 || a.At > shelfMaxDate || a.Tier < 0 || a.Tier > 5 ||
		a.Frequency != "" && !shelfText(a.Frequency, 96) || len(a.Stages) > shelfLimit {
		return empty, false
	}
	if a.Level != "" {
		levels := [...]string{"", "Bronze", "Silber", "Gold", "Diamant", "Legendär"}
		if a.Level != levels[a.Tier] {
			return empty, false
		}
	}
	balance, ok := shelfBalance(a.Balance)
	if !ok {
		return empty, false
	}
	out := LeagueAward{Mode: a.Mode, Family: a.Family, Kind: a.Kind, Title: a.Title, Detail: a.Detail,
		At: a.At, Tier: a.Tier, Level: a.Level, Frequency: a.Frequency, Balance: balance}
	if a.First != nil {
		if a.First.At < 1 || a.First.At > shelfMaxDate {
			return empty, false
		}
		out.FirstAt = a.First.At
	}
	for _, stage := range a.Stages {
		// Stages are in confirmed order. A corrected end time can be earlier
		// than the previous entry's timestamp, so never reorder by wall clock.
		balance, valid := shelfBalance(stage.Balance)
		if !valid || stage.At <= 0 || stage.At > shelfMaxDate || stage.Tier < 0 || stage.Tier > 5 {
			return empty, false
		}
		var value string
		if a.Family == "badge" {
			var n int64
			if json.Unmarshal(stage.Value, &n) != nil || n < 1 || n >= 1<<53 {
				return empty, false
			}
			value = strconv.FormatInt(n, 10)
		} else if a.Family != "record" || json.Unmarshal(stage.Value, &value) != nil || !shelfText(value, 240) {
			return empty, false
		}
		out.Stages = append(out.Stages, LeagueAwardStage{At: stage.At, Value: value, Tier: stage.Tier, Balance: balance})
	}
	return out, true
}

// The profile contains only the current mode's items, but pins are shared
// across modes. A local pin must be an exact copy of an earned item.
func leagueInventory(mode string, items, pins []leagueAwardReply) (*LeagueShelf, bool) {
	if items == nil || pins == nil || len(items) > shelfLimit || len(pins) > 3 {
		return nil, false
	}
	out := &LeagueShelf{Items: make([]LeagueAward, len(items)), Pins: make([]LeagueAward, len(pins))}
	earned := make(map[string]int, len(items))
	for i, item := range items {
		if _, duplicate := earned[item.Key]; duplicate || item.Mode != mode && item.Mode != "both" {
			return nil, false
		}
		award, valid := item.award()
		if !valid {
			return nil, false
		}
		earned[item.Key], out.Items[i] = i, award
	}
	var selected [3]string
	for i, pin := range pins {
		if slices.Contains(selected[:i], pin.Key) {
			return nil, false
		}
		selected[i] = pin.Key
		if pin.Mode == mode || pin.Mode == "both" {
			j, ok := earned[pin.Key]
			if !ok || !reflect.DeepEqual(items[j], pin) {
				return nil, false
			}
			out.Pins[i] = out.Items[j]
		} else {
			award, valid := pin.award()
			if _, conflict := earned[pin.Key]; conflict || !valid {
				return nil, false
			}
			out.Pins[i] = award
		}
	}
	return out, true
}

func (p leagueProfileReply) checkedShelf() (*LeagueShelf, bool) {
	// Earlier profile responses had no collection at all.
	if p.Items == nil {
		return nil, true
	}
	var items, pins []leagueAwardReply
	var reigns []leagueReignReply
	if json.Unmarshal(p.Items, &items) != nil || json.Unmarshal(p.Pins, &pins) != nil ||
		json.Unmarshal(p.Reigns, &reigns) != nil || reigns == nil || len(reigns) > shelfLimit {
		return nil, false
	}
	out, valid := leagueInventory(p.Mode, items, pins)
	if !valid {
		return nil, false
	}
	out.Reigns = make([]LeagueShelfReign, len(reigns))
	seen := make(map[string]bool, len(reigns))
	var lastEnd int64
	current := false
	for i, r := range reigns {
		if !idPattern.MatchString(r.ID) || seen[r.ID] || current || !leagueCounts(r.Defenses) ||
			r.Start <= 0 || r.Start > shelfMaxDate || r.Start < lastEnd ||
			r.Player != 0 && r.Player != p.Player.ID || !optionalRecordField(r.Name, p.Player.Name) ||
			!optionalRecordField(r.Mode, p.Mode) {
			return nil, false
		}
		seen[r.ID] = true
		var end int64
		if string(r.End) == "null" {
			current = true
		} else if json.Unmarshal(r.End, &end) != nil || end < r.Start || end > shelfMaxDate {
			return nil, false
		}
		out.Reigns[len(reigns)-1-i] = LeagueShelfReign{Start: r.Start, End: end, Defenses: *r.Defenses}
		lastEnd = end
	}
	if p.Champion == nil || current != *p.Champion {
		return nil, false
	}
	return out, true
}

// A choice stays stable across successful saves. The separate design ref
// still binds the edit to one profile revision and the original pin order.
func (s *leagueEditorSnapshot) pinChoices(token string, items, pins []leagueAwardReply) bool {
	// Older replies carried only keys and titles. Retain those pins on a
	// text-only save but never issue selectable references for partial data.
	if items == nil {
		return true
	}
	if len(items) > 0 && items[0].Family == "" || len(pins) > 0 && pins[0].Family == "" {
		for _, list := range [][]leagueAwardReply{items, pins} {
			for _, item := range list {
				if item.Family != "" {
					return false
				}
			}
		}
		return true
	}
	out, valid := leagueInventory(s.view.Mode, items, pins)
	if !valid {
		return false
	}
	s.choices = make(map[string]string, len(items)+len(pins))
	s.view.Choices = make([]LeaguePinChoice, 0, len(items)+len(pins))
	s.view.Design.Pins = make([]string, len(pins))
	add := func(row leagueAwardReply, award LeagueAward) bool {
		ref := designRef(token, "bngpilot/league-pin/v1", s.view.Mode, s.view.Name, s.owner, row)
		if ref == "" || s.choices[ref] != "" || len(s.choices) >= shelfLimit {
			return false
		}
		s.choices[ref] = row.Key
		slot := slices.Index(s.keys[:], row.Key) + 1
		s.view.Choices = append(s.view.Choices, LeaguePinChoice{LeagueAward: award, Ref: ref, Slot: slot})
		if slot != 0 {
			s.view.Design.Pins[slot-1] = ref
		}
		return true
	}
	for i, item := range items {
		if !add(item, out.Items[i]) {
			return false
		}
	}
	for i, pin := range pins {
		if pin.Mode != s.view.Mode && pin.Mode != "both" && !add(pin, out.Pins[i]) {
			return false
		}
	}
	return true
}
