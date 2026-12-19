package portal

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// CompletedSeries is a public result attached to a numbered bracket card.
// Never expose a private match, series, or player ID through this object.
type CompletedSeries struct {
	BestOf  int      `json:"bestOf"`
	Rated   bool     `json:"rated"`
	Rounds  []string `json:"rounds"`
	Seconds int64    `json:"seconds"`
}

func parseCompletedSeries(raw json.RawMessage) (*CompletedSeries, error) {
	// Consume exactly four distinct, case-sensitive fields. Zero seconds
	// and an unrated game are valid, but null or missing values are not.
	var s CompletedSeries
	var seconds *int64
	var rated *bool
	fields := map[json.Token]any{
		"bestOf": &s.BestOf, "rated": &rated, "rounds": &s.Rounds, "seconds": &seconds,
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return nil, ErrProtocol
	}
	for d.More() {
		key, err := d.Token()
		if err != nil || fields[key] == nil || d.Decode(fields[key]) != nil {
			return nil, ErrProtocol
		}
		delete(fields, key)
	}
	if len(fields) != 0 || rated == nil || seconds == nil || *seconds < 0 || *seconds > 86400*int64(len(s.Rounds)) ||
		(s.BestOf != 1 && s.BestOf != 3) || len(s.Rounds) == 0 {
		return nil, ErrProtocol
	}
	s.Rated, s.Seconds = *rated, *seconds
	return &s, nil
}

func (s CompletedSeries) matchesCup(cup *Cup) bool {
	// The portal promotes a sanctioned title bout to best-of-three even
	// when the other cards in the same rated tournament are best-of-one.
	return cup != nil && cup.Rated == s.Rated &&
		(cup.BestOf == s.BestOf || cup.Rated && cup.BestOf == 1 && s.BestOf == 3)
}

// Navigation uses the public pair number and the slot in the tree, never
// a private match ID. Neither key may point to another card on the same read.
func (t Tournament) validCompletedSeries() bool {
	if !slices.ContainsFunc(t.Pairs, func(p Pairing) bool { return p.CompletedSeries != nil }) {
		return true
	}
	players := make(map[string]bool, len(t.Players))
	for _, name := range t.Players {
		players[name] = true
	}
	ids := make(map[int64]int, len(t.Pairs))
	slots := make(map[[2]int]int, len(t.Pairs))
	for _, pair := range t.Pairs {
		ids[pair.ID]++
		slots[[2]int{pair.Round, pair.Position}]++
	}
	for _, p := range t.Pairs {
		if s := p.CompletedSeries; s != nil && (!t.Started || !s.matchesCup(t.Cup) ||
			!players[p.Guest] || !players[p.Host] || ids[p.ID] != 1 || slots[[2]int{p.Round, p.Position}] != 1) {
			return false
		}
	}
	return true
}

func (s CompletedSeries) matches(p Pairing) bool {
	if p.ID <= 0 || p.ID >= 1<<53 || p.Round < 0 || p.Position < 0 || p.State != "confirmed" || p.Voided || p.Reopen ||
		!profileName(p.Guest) || !profileName(p.Host) || strings.EqualFold(p.Guest, p.Host) {
		return false
	}
	// A drawn Bo1 remains drawn after the organizer chooses who advances.
	// The separate bracket score may then be arbitrary organizer text.
	if p.Draw {
		return s.BestOf == 1 && len(s.Rounds) == 1 && s.Rounds[0] == "draw" &&
			(p.Winner == "" && p.Score == "" || !p.Decide && (p.Winner == p.Guest || p.Winner == p.Host))
	}
	if p.Decide {
		return false
	}
	// Draws extend a Bo3. Nothing may follow the deciding round.
	var guest, host int
	for i, result := range s.Rounds {
		switch result {
		case "guest":
			guest++
		case "host":
			host++
		case "draw":
		default:
			return false
		}
		if (s.BestOf == 1 || guest == 2 || host == 2) != (i == len(s.Rounds)-1) {
			return false
		}
	}
	return (guest > host && p.Winner == p.Guest || host > guest && p.Winner == p.Host) &&
		p.Score == strconv.Itoa(max(guest, host))+":"+strconv.Itoa(min(guest, host))
}
