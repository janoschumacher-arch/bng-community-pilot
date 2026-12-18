package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// ErrLinkedRematchNotSent proves that the write was never attempted. After
// handing the POST to the transport even a timeout can mean it was committed.
var ErrLinkedRematchNotSent = errors.New("Die Revanche wurde nicht gesendet.")

// ErrLinkedRematchUnavailable is a deliberate refusal of this pairing.
// Never relay raw API errors or the participants' internal IDs to Wails.
var ErrLinkedRematchUnavailable = errors.New("Für diese Serie ist keine Liga-Revanche freigegeben. Prüfe Paarlimit, Frist und offene Pflichtduelle im Portal.")

var (
	linkedName     = regexp.MustCompile(`^[!-~]{1,16}$`)
	linkedRoom     = regexp.MustCompile(`^[ -~]{1,19}$`)
	errNoLastRound = errors.New("kein Nachweis der letzten Runde")
)

// LinkedRematch requires the original, confirmed match from the current
// player's authenticated Home. The requesting player will be the new guest.
func (c *Client) LinkedRematch(ctx context.Context, token string, source Match, bestOf int) (MatchCreated, error) {
	return c.LinkedRematchChecked(ctx, token, source, bestOf, func(string, string) bool { return true })
}

// LinkedRematchChecked resolves both aliases afresh. The caller can reserve
// them together immediately before the only write. Never accept an alias
// supplied by the desktop window as proof of a completed series.
func (c *Client) LinkedRematchChecked(ctx context.Context, token string, source Match, bestOf int, allow func(series, last string) bool) (MatchCreated, error) {
	if allow == nil {
		return MatchCreated{}, errors.Join(ErrLinkedRematchNotSent, ErrLinkedRematchUnavailable)
	}
	plan, err := c.prepareLinkedRematch(ctx, token, source, bestOf)
	if err != nil || ctx.Err() != nil {
		return MatchCreated{}, fmt.Errorf("%w: %w", ErrLinkedRematchNotSent, errors.Join(err, ctx.Err()))
	}
	body := map[string]string{
		"action": "play", "kind": "rematch", "mode": source.Mode,
		"server": source.Server, "room": source.Room, "bestOf": strconv.Itoa(bestOf),
		"opponent": plan.opponent, "rematch": plan.series,
	}
	var answer struct {
		Location string `json:"location"`
	}
	if !allow(plan.series, plan.last) {
		return MatchCreated{}, errors.Join(ErrLinkedRematchNotSent, ErrLinkedRematchUnavailable)
	}
	if err := ctx.Err(); err != nil {
		return MatchCreated{}, errors.Join(ErrLinkedRematchNotSent, err)
	}
	if err := c.callQuery(ctx, http.MethodPost, "/api/client/league/match", nil, token, body, &answer); err != nil {
		if ctx.Err() != nil {
			return MatchCreated{}, errors.Join(err, ctx.Err())
		}
		return MatchCreated{}, err
	}
	id, ok := strings.CutPrefix(answer.Location, "/matches/")
	if !ok || !idPattern.MatchString(id) || id == plan.series || id == plan.last {
		return MatchCreated{}, c.protocol("die Revanche hat keine eindeutige neue Kennung")
	}
	return MatchCreated{ID: id}, nil
}

type linkedPlan struct {
	series, last, opponent string
	view                   *SeriesView
}

type linkedGame struct {
	roundSeriesEntry
	Title      bool    `json:"title"`
	Formal     bool    `json:"formal"`
	Tournament *string `json:"tournament"`
}

func (c *Client) linkedGame(ctx context.Context, token, mode, id string) (linkedGame, error) {
	var g linkedGame
	q := url.Values{"mode": {mode}, "id": {id}}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/game", q, token, nil, &g); err != nil {
		return linkedGame{}, err
	}
	// Public game data for a non-participant never contains match.
	if g.ID != id || g.Mode != mode || !idPattern.MatchString(g.Match) || g.State != "done" ||
		(g.Kind != "regular" && g.Kind != "rematch") || g.Title || g.Formal || g.Tournament != nil ||
		g.view() == nil || !*g.Rated {
		return linkedGame{}, c.protocol("keine eigene, abgeschlossene und gewertete Ladder-Serie")
	}
	return g, nil
}

type linkedHistory struct {
	self, rival int64
	eligible    map[string]bool
}

// No profile ID is supplied: only the signed-in account's own profile can
// bind both numeric participants to the names in Home. Keep IDs private.
func (c *Client) linkedHistory(ctx context.Context, token string, source Match) (linkedHistory, error) {
	other := source.Host
	if source.Role == RoleHost {
		other = source.Opponent
	}
	h := linkedHistory{eligible: make(map[string]bool)}
	seen := make(map[string]bool)
	q := url.Values{"mode": {source.Mode}}
	// Home retains 30 recent matches. Profile history uses pages of 20.
	// Fail closed if the source cannot be proven inside this window.
	for page := 0; page < 2; page++ {
		var p struct {
			Mode   string
			Player struct {
				ID   int64
				Name string
			}
			Private *struct{}
			History struct {
				Page    int
				More    bool
				Entries []struct {
					ID, Name     string
					Rival        int64
					Rated, Title bool
					Cup          *string
				}
			}
		}
		if page > 0 {
			q.Set("page", strconv.Itoa(page))
		}
		if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/profile", q, token, nil, &p); err != nil {
			return linkedHistory{}, err
		}
		if p.Mode != source.Mode || p.Private == nil || p.Player.Name != source.Self() ||
			p.Player.ID < 1 || p.Player.ID >= 1<<53 || page > 0 && p.Player.ID != h.self ||
			p.History.Page != page || p.History.Entries == nil || len(p.History.Entries) > 20 ||
			p.History.More && len(p.History.Entries) != 20 {
			return linkedHistory{}, c.protocol("die persönliche Serienhistorie ist nicht eindeutig")
		}
		h.self = p.Player.ID
		for _, row := range p.History.Entries {
			if !idPattern.MatchString(row.ID) || seen[row.ID] || row.Rival < 1 || row.Rival >= 1<<53 ||
				row.Rival == h.self || !linkedName.MatchString(row.Name) {
				return linkedHistory{}, c.protocol("ungültige Serienhistorie")
			}
			seen[row.ID] = true
			if row.Name != other {
				continue
			}
			if h.rival != 0 && h.rival != row.Rival {
				return linkedHistory{}, c.protocol("der Gegner ist nicht eindeutig")
			}
			h.rival = row.Rival
			h.eligible[row.ID] = row.Rated && !row.Title && row.Cup == nil
		}
		if !p.History.More || h.eligible[source.ID] {
			break
		}
	}
	if h.rival == 0 {
		return linkedHistory{}, errors.Join(errNoLastRound, c.protocol("der Gegner fehlt in der eigenen Serienhistorie"))
	}
	return h, nil
}

func (source Match) linkedSource() bool {
	return idPattern.MatchString(source.ID) && (source.Mode == "bng" || source.Mode == "roper") &&
		source.State == "confirmed" && !source.Tournament && source.Self() != "" && source.Winner != nil &&
		linkedName.MatchString(source.Host) && linkedName.MatchString(source.Opponent) &&
		!strings.EqualFold(source.Host, source.Opponent) && serverTexts[source.Server] != "" &&
		linkedRoom.MatchString(source.Room) && strings.TrimSpace(source.Room) == source.Room
}

func (c *Client) prepareLinkedRematch(ctx context.Context, token string, source Match, bestOf int) (linkedPlan, error) {
	if token == "" || strings.ContainsAny(token, " \t\r\n") || (bestOf != 1 && bestOf != 3) || !source.linkedSource() {
		return linkedPlan{}, c.protocol("ungültige Ausgangsrunde für eine Revanche")
	}
	g, err := c.linkedGame(ctx, token, source.Mode, source.ID)
	var api *APIError
	if err != nil && (!errors.As(err, &api) || api.Status != http.StatusNotFound) {
		return linkedPlan{}, err
	}
	return c.resolveLinkedRematch(ctx, token, source, g)
}

// Both the preview and the write need the same private proof. An empty
// game is allowed only after /game returned 404 for the selected round.
func (c *Client) resolveLinkedRematch(ctx context.Context, token string, source Match, g linkedGame) (linkedPlan, error) {
	h, err := c.linkedHistory(ctx, token, source)
	if err != nil {
		return linkedPlan{}, err
	}
	opponent := strconv.FormatInt(h.rival, 10)
	q := url.Values{"mode": {source.Mode}, "opponent": {opponent}}
	var list struct {
		Mode        string
		Invitations []roundSeriesEntry
		Rights      struct {
			Rated    *bool
			Priority *bool
			Rematch  json.RawMessage
		}
	}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/match", q, token, nil, &list); err != nil {
		return linkedPlan{}, err
	}
	// rights.rematch is a series UUID when allowed, otherwise false or null.
	var id string
	if list.Mode != source.Mode || list.Invitations == nil || list.Rights.Rated == nil || list.Rights.Priority == nil || len(list.Rights.Rematch) == 0 {
		return linkedPlan{}, c.protocol("unvollständige Freigabe der Liga-Revanche")
	}
	if !*list.Rights.Rated || *list.Rights.Priority || string(list.Rights.Rematch) == "null" ||
		string(list.Rights.Rematch) == "false" {
		return linkedPlan{}, errors.Join(ErrLinkedRematchUnavailable, c.protocol("keine Freigabe für diese Paarung"))
	}
	if json.Unmarshal(list.Rights.Rematch, &id) != nil || !h.eligible[id] || g.ID != "" && g.ID != id {
		return linkedPlan{}, c.protocol("die freigegebene Serie passt nicht zur Ausgangsrunde")
	}
	seen := make(map[string]bool)
	for _, open := range list.Invitations {
		if !open.uniqueOpen(source.Mode, seen) || open.view() == nil ||
			(open.PC != h.self && open.Android != h.self) || open.PC == h.rival || open.Android == h.rival ||
			open.ID == id || open.Match == id || open.ID == source.ID || open.Match == source.ID {
			return linkedPlan{}, c.protocol("prüfe zuerst die offenen Serien")
		}
	}
	if g.ID == "" {
		// Only a 404 on the round ID can reach this path. Resolve only the
		// exact series offered by the portal, never a guessed pair or score.
		if id == source.ID {
			return linkedPlan{}, c.protocol("die Ausgangsserie ist nicht mehr verfügbar")
		}
		g, err = c.linkedGame(ctx, token, source.Mode, id)
		if err != nil {
			return linkedPlan{}, err
		}
		if g.Match != source.ID {
			return linkedPlan{}, errors.Join(errNoLastRound, c.protocol("die Runde gehört nicht nachweislich zur freigegebenen Serie"))
		}
	}
	guest, host := h.self, h.rival
	if source.Role == RoleHost {
		guest, host = host, guest
	}
	if g.PC != guest || g.Android != host {
		return linkedPlan{}, c.protocol("die Rollen in der Ausgangsserie stimmen nicht überein")
	}
	round := g.Rounds[0]
	if g.Match == source.ID {
		round = g.Rounds[len(g.Rounds)-1]
	}
	if !(round == nil && *source.Winner == "draw" || round != nil &&
		(*round == guest && *source.Winner == "pc" || *round == host && *source.Winner == "android")) {
		return linkedPlan{}, c.protocol("das Rundenergebnis gehört nicht zu dieser Serie")
	}
	return linkedPlan{series: id, last: g.Match, opponent: opponent, view: g.view()}, nil
}
