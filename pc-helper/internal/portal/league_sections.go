package portal

import (
	"encoding/json"
	"slices"
	"strings"
)

// LeagueSection preserves the author's order. "about" and "guest" only
// locate the independently checked biography and guestbook in that order.
type LeagueSection struct {
	Kind    string       `json:"kind"`
	Entries []LeaguePost `json:"entries,omitempty"`
}

// HistoryIndex points into this response's checked history. A game from
// another page, mode or rival has only a session-bound PostRef instead.
type LeaguePost struct {
	At           int64          `json:"at"`
	Caption      string         `json:"caption"`
	Avatar       map[string]any `json:"avatar,omitempty"`
	HistoryIndex *int           `json:"historyIndex,omitempty"`
	PostRef      string         `json:"postRef,omitempty"`
}

// Match the exact set of cosmetic choices in the bundled avatar/art.js v1.
// Only these short catalogue identifiers cross the bridge, never SVG or URLs.
const outfitDyes = "midnight chestnut honey pearl silver velvet tomato ocean spruce plum sun teal"

var outfitCatalogue = map[string]string{
	"skin":      "pink red blue yellow green coral mint lilac lemon berry sand ice",
	"eyes":      "classic round gaze blink joy focused wonder sleepy ponder gleam",
	"brow":      "classic quirk arch flat storm doubt little proud none",
	"mouth":     "classic sly laugh oh grin stern thought cheeky frown whistle smug beam unsure",
	"hair":      "none wave punk bob part curl crest swoop tuft",
	"hat":       "none bowler top cap pirate crown viking west band santa music sailor knit chef beret safari wizard",
	"glasses":   "none round mono patch sun reader heart aviator visor cat sport",
	"beard":     "none handle brush curl pencil goatee side full tuft horseshoe fork",
	"neck":      "none bow scarf tie collar medal pearls cape ruff kerchief chain",
	"bg":        "none sun sea night grid dots cheese rings dawn heart ice flash pitch",
	"frame":     "none classic gold dashed corner rivet stamp braid sparkle",
	"hairColor": outfitDyes, "hatColor": outfitDyes, "trim": outfitDyes,
	"lensColor": outfitDyes, "beardColor": outfitDyes, "neckColor": outfitDyes,
}

func checkedOutfit(raw json.RawMessage) map[string]any {
	var outfit map[string]any
	if len(raw) > 4096 || json.Unmarshal(raw, &outfit) != nil || len(outfit) != len(outfitCatalogue)+1 || outfit["v"] != float64(1) {
		return nil
	}
	for key, options := range outfitCatalogue {
		choice, ok := outfit[key].(string)
		if !ok || !slices.Contains(strings.Fields(options), choice) {
			return nil
		}
	}
	return outfit
}

type leaguePostReply struct {
	ID, Author, At int64
	Kind, Name     string
	Removed        *bool
	Caption        *string
	Avatar, Game   json.RawMessage
}

func (p leagueProfileReply) checkedSections(link func(leaguePostReply, string) string) ([]LeagueSection, bool) {
	if p.Private != nil || len(p.Order) > len(designSections) {
		return nil, false
	}
	sections := make([]LeagueSection, 0, len(p.Order))
	visible := map[string]int{}
	for index, kind := range p.Order {
		if !slices.Contains(designSections[:], kind) || slices.Contains(p.Order[:index], kind) {
			return nil, false
		}
		if kind != "about" && kind != "guest" {
			visible[kind] = index
		}
		sections = append(sections, LeagueSection{Kind: kind})
	}
	// Older profiles have no posts array. A hidden section is never an
	// invitation to read its contents from the private editing projection.
	if len(visible) == 0 || len(p.Posts) == 0 || string(p.Posts) == "null" {
		return sections, true
	}
	var rows []leaguePostReply
	if json.Unmarshal(p.Posts, &rows) != nil || len(rows) > guestLimit+8+8+100 {
		return nil, false
	}
	ids := map[int64]bool{}
	games := map[[2]string]bool{}
	for _, row := range rows {
		if row.ID > 0 && ids[row.ID] {
			return nil, false
		}
		ids[row.ID] = true
		index, show := visible[row.Kind]
		if !show {
			continue
		}
		if row.Removed == nil || *row.Removed || row.ID <= 0 || row.ID >= 1<<53 ||
			row.Author != p.Player.ID || row.Name != p.Player.Name || row.At <= 0 || row.At > 8640000000000000 || row.Caption == nil {
			return nil, false
		}
		cap, limit := 8, 80
		switch row.Kind {
		case "favorite":
			limit = 120
		case "report":
			cap, limit = 100, 750
		}
		text, ok := designText(*row.Caption, limit)
		section := &sections[index]
		if !ok || text != *row.Caption || text == "" && row.Kind == "report" || len(section.Entries) >= cap {
			return nil, false
		}
		post := LeaguePost{At: row.At, Caption: text}
		if row.Kind == "gallery" {
			post.Avatar = checkedOutfit(row.Avatar)
			if post.Avatar == nil || row.Game != nil {
				return nil, false
			}
		} else {
			var game string
			if row.Avatar != nil && string(row.Avatar) != "null" || json.Unmarshal(row.Game, &game) != nil || !idPattern.MatchString(game) {
				return nil, false
			}
			key := [2]string{row.Kind, game}
			if games[key] {
				return nil, false
			}
			games[key] = true
			for i, h := range p.History.Entries {
				if h.ID == game {
					if post.HistoryIndex != nil {
						return nil, false
					}
					post.HistoryIndex = &i
				}
			}
			if post.HistoryIndex == nil {
				post.PostRef = link(row, game)
			}
		}
		section.Entries = append(section.Entries, post)
	}
	return sections, true
}
