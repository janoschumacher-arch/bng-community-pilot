package portal

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

var (
	ErrLeaguePostsChanged     = errors.New("Die Beiträge haben sich geändert. Lade deine Beiträge erneut.")
	ErrLeaguePostsUnconfirmed = errors.New("Die Änderung ist nicht bestätigt. Prüfe deine Beiträge vor einem weiteren Versuch.")
)

// LeaguePosts is the private response to a single management command. Never
// feed it to visitor profiles, notifications, cached Home or the report queue.
type LeaguePosts struct {
	Name        string            `json:"name"`
	Mode        string            `json:"mode"`
	Page        int               `json:"page"`
	TargetIndex *int              `json:"targetIndex,omitempty"`
	More        bool              `json:"more"`
	Guarded     bool              `json:"guarded,omitempty"`
	Visible     []string          `json:"visible"`
	GalleryRef  string            `json:"galleryRef,omitempty"`
	Games       []LeaguePostGame  `json:"games"`
	Entries     []LeaguePostEntry `json:"entries"`
}

type LeaguePostGame struct {
	Name        string `json:"name"`
	Score       string `json:"score"`
	Result      string `json:"result"`
	At          int64  `json:"at"`
	Rated       bool   `json:"rated"`
	FavoriteRef string `json:"favoriteRef,omitempty"`
	ReportRef   string `json:"reportRef,omitempty"`
}

type LeaguePostEntry struct {
	Kind      string         `json:"kind"`
	Caption   string         `json:"caption"`
	At        int64          `json:"at"`
	Avatar    map[string]any `json:"avatar,omitempty"`
	GameIndex *int           `json:"gameIndex,omitempty"`
	Removed   bool           `json:"removed"`
	EditRef   string         `json:"editRef,omitempty"`
	DeleteRef string         `json:"deleteRef"`
}

const maxProfilePosts = 8 + 8 + 100

func postCaption(kind, text string) (string, bool) {
	var limit int
	switch kind {
	case "gallery":
		limit = 80
	case "favorite":
		limit = 120
	case "report":
		limit = 750
	default:
		return "", false
	}
	value, ok := designText(text, limit)
	return value, ok && (kind != "report" || value != "")
}

func ValidLeaguePostsRequest(r CommunityRequest) bool {
	if r.AccountRevision == 0 || r.Page < 0 || r.Page > 1000000 || (r.Mode != "bng" && r.Mode != "roper") {
		return false
	}
	want := CommunityRequest{Action: r.Action, AccountRevision: r.AccountRevision, Page: r.Page, Mode: r.Mode}
	switch r.Action {
	case "league-posts":
		return r == want
	case "league-game-report":
		want.Name, want.Ref, want.Days, want.Rivals = r.Name, r.Ref, r.Days, r.Rivals
		return r == want && ValidGameSelection(r)
	case "league-round-report":
		want.ID = r.ID
		return r == want && r.Page == 0 && idPattern.MatchString(r.ID)
	}
	action, kind, ok := strings.Cut(strings.TrimPrefix(r.Action, "league-"), "-")
	if !ok || !strings.HasPrefix(r.Action, "league-") || !gameRef.MatchString(r.Ref) {
		return false
	}
	want.Ref = r.Ref
	switch action {
	case "add", "edit":
		want.Text = r.Text
		_, ok = postCaption(kind, r.Text)
	case "delete":
		ok = kind == "gallery" || kind == "favorite" || kind == "report"
	default:
		return false
	}
	return ok && r == want
}

// Only Go handles internal player numbers, row IDs, avatar identity and game
// IDs. The desktop can select one offered reference, not supply a target.
type managedPost struct {
	kind, caption, game string
	at                  int64
	removed             bool
	avatar              map[string]any
}

type postSelection struct {
	action, game string
	id           int64
}

type postsSnapshot struct {
	view            LeaguePosts
	owner, revision int64
	rows            map[int64]managedPost
	selections      map[string]postSelection
	historyRef      string
}

// Only omission denotes a legacy portal. Never downgrade an unsupported,
// null or repeated capability to an unguarded write.
type postGuard bool

func (g *postGuard) UnmarshalJSON(raw []byte) error {
	if *g || string(raw) != "1" {
		return ErrProtocol
	}
	*g = true
	return nil
}

func (c *Client) readLeaguePosts(ctx context.Context, token, account string, r CommunityRequest) (*postsSnapshot, error) {
	q := url.Values{"mode": {r.Mode}, "page": {strconv.Itoa(r.Page)}, "tab": {"matches"}}
	var p leagueProfileReply
	if err := c.callQuery(ctx, http.MethodGet, editorPath, q, token, nil, &p); err != nil {
		return nil, err
	}
	current := p.managedPosts(token, account, r, nil)
	if current == nil {
		return nil, c.protocol("die eigenen Beiträge sind unvollständig oder passen nicht zur Anmeldung")
	}
	return current, nil
}

func (p leagueProfileReply) managedPosts(token, account string, r CommunityRequest, target *reportGame) *postsSnapshot {
	var private struct {
		Revision *int64
		Guard    postGuard `json:"postGuard"`
		Posts    []leaguePostReply
	}
	var public []leaguePostReply
	if p.Player.Name != account || p.Player.ID < 1 || p.Player.ID >= 1<<53 || p.Mode != r.Mode || p.Order == nil || len(p.Order) > len(designSections) ||
		p.Comparison != nil || json.Unmarshal(p.Private, &private) != nil || private.Revision == nil || *private.Revision < 0 || *private.Revision >= 1<<53 ||
		private.Posts == nil || len(private.Posts) > maxProfilePosts || json.Unmarshal(p.Posts, &public) != nil || public == nil || len(public) > guestLimit+maxProfilePosts {
		return nil
	}
	history, ok := p.checkedHistory(account, 0, r.Page)
	if !ok {
		return nil
	}
	s := &postsSnapshot{
		view: LeaguePosts{Name: account, Mode: p.Mode, Page: r.Page, More: history.More, Guarded: bool(private.Guard), Visible: []string{},
			Games: make([]LeaguePostGame, len(history.Entries)), Entries: make([]LeaguePostEntry, len(private.Posts))},
		owner: p.Player.ID, revision: *private.Revision, rows: make(map[int64]managedPost), selections: make(map[string]postSelection),
	}
	for i, key := range p.Order {
		if !slices.Contains(designSections[:], key) || slices.Contains(p.Order[:i], key) {
			return nil
		}
		if key != "about" && key != "guest" {
			s.view.Visible = append(s.view.Visible, key)
		}
	}
	indices := map[string]int{}
	for i, game := range history.Entries {
		row := p.History.Entries[i]
		if !confirmedPostScore(game, row.Rounds, s.owner, row.Rival) {
			return nil
		}
		if target != nil && row.ID == target.series.ID {
			if !target.matches(p.historyTarget(i, &game, "profile", true)) {
				return nil
			}
			s.view.TargetIndex = &i
		}
		indices[row.ID] = i
		s.view.Games[i] = LeaguePostGame{Name: game.Name, Score: game.Score, Result: game.Result, At: game.At, Rated: game.Rated}
	}
	// A missing private row must not be misread as a successful deletion.
	// Require the public subset to match, ignoring incoming guestbook entries.
	published := map[int64]leaguePostReply{}
	guestIDs := map[int64]bool{}
	for _, row := range public {
		if row.ID < 1 || guestIDs[row.ID] || published[row.ID].ID != 0 || !slices.Contains(p.Order, row.Kind) {
			return nil
		}
		if row.Kind == "guest" {
			if row.Author == s.owner || len(guestIDs) >= guestLimit {
				return nil
			}
			guestIDs[row.ID] = true
			continue
		}
		published[row.ID] = row
	}
	counts := map[string]int{}
	linked := map[[2]string]bool{}
	outfits := map[string]bool{}
	for i, row := range private.Posts {
		if row.ID < 1 || row.ID >= 1e15 || guestIDs[row.ID] || s.rows[row.ID].kind != "" || row.Author != s.owner || row.Name != account ||
			row.Caption == nil || row.Removed == nil || row.At < 1 || row.At > 8640000000000000 {
			return nil
		}
		caption, valid := postCaption(row.Kind, *row.Caption)
		if !valid || caption != *row.Caption {
			return nil
		}
		counts[row.Kind]++
		if counts[row.Kind] > 8 && row.Kind != "report" || counts[row.Kind] > 100 {
			return nil
		}
		if slices.Contains(s.view.Visible, row.Kind) && !*row.Removed {
			if !reflect.DeepEqual(row, published[row.ID]) {
				return nil
			}
			delete(published, row.ID)
		}
		entry := LeaguePostEntry{Kind: row.Kind, Caption: caption, At: row.At, Removed: *row.Removed}
		var game string
		switch {
		case row.Kind == "gallery":
			entry.Avatar = checkedOutfit(row.Avatar)
			if entry.Removed || entry.Avatar == nil || row.Game != nil {
				return nil
			}
			config, _ := json.Marshal(entry.Avatar)
			if outfits[string(config)] {
				return nil
			}
			outfits[string(config)] = true
		case row.Avatar != nil && string(row.Avatar) != "null":
			return nil
		case entry.Removed:
			// profiles.linkedPosts omits the game of an annulled series.
			if row.Game != nil {
				return nil
			}
		default:
			if json.Unmarshal(row.Game, &game) != nil || !idPattern.MatchString(game) {
				return nil
			}
			key := [2]string{row.Kind, game}
			if linked[key] {
				return nil
			}
			linked[key] = true
			if index, ok := indices[game]; ok {
				entry.GameIndex = &index
			}
		}
		s.view.Entries[i] = entry
		s.rows[row.ID] = managedPost{kind: row.Kind, caption: caption, game: game, at: row.At, removed: entry.Removed, avatar: entry.Avatar}
	}
	if len(published) != 0 {
		return nil
	}
	// Bind the previous display, login, page, visibility and portal support
	// to every action. A portal change requires a new selection.
	// Computing the snapshot once keeps this linear at the 100-report limit.
	s.historyRef = designRef(token, "bngpilot/league-posts/history/v1", account, r.AccountRevision, s.owner, r.Mode, p.History)
	base := designRef(token, "bngpilot/league-posts/v2", s.historyRef, s.revision, s.view.Guarded, p.Order, private.Posts)
	if s.historyRef == "" || base == "" {
		return nil
	}
	offer := func(action string, id int64, game string) string {
		ref := designRef(token, "bngpilot/league-posts/selection/v1", base, action, id, game)
		s.selections[ref] = postSelection{action: action, id: id, game: game}
		return ref
	}
	if counts["gallery"] < 8 {
		s.view.GalleryRef = offer("league-add-gallery", 0, "")
	}
	for i, row := range p.History.Entries {
		if counts["favorite"] < 8 && !linked[[2]string{"favorite", row.ID}] {
			s.view.Games[i].FavoriteRef = offer("league-add-favorite", 0, row.ID)
		}
		if counts["report"] < 100 && !linked[[2]string{"report", row.ID}] {
			s.view.Games[i].ReportRef = offer("league-add-report", 0, row.ID)
		}
	}
	for i, row := range private.Posts {
		if !*row.Removed {
			s.view.Entries[i].EditRef = offer("league-edit-"+row.Kind, row.ID, "")
		}
		s.view.Entries[i].DeleteRef = offer("league-delete-"+row.Kind, row.ID, "")
	}
	return s
}

func confirmedPostScore(game LeagueGame, rounds []*int64, owner, rival int64) bool {
	wins, losses := 0, 0
	for _, winner := range rounds {
		if wins == 2 || losses == 2 {
			return false
		}
		if winner == nil {
			continue
		}
		switch *winner {
		case owner:
			wins++
		case rival:
			losses++
		default:
			return false
		}
	}
	if len(rounds) == 0 || len(rounds) > 1 && max(wins, losses) != 2 || game.Score != strconv.Itoa(wins)+":"+strconv.Itoa(losses) {
		return false
	}
	return wins > losses && game.Result == "S" || wins < losses && game.Result == "N" || wins == losses && game.Result == "U"
}

// LeaguePosts only writes after resolving an offered selection against a
// fresh private read. A supporting portal checks the section's visibility and
// profile revision in the same transaction as the previous text version.
// No write is queued or retried after a missing receipt.
func (c *Client) LeaguePosts(ctx context.Context, token, account string, r CommunityRequest) (*LeaguePosts, error) {
	if !ValidLeaguePostsRequest(r) || token == "" || strings.ContainsAny(token, " \t\r\n") || !profileName(account) {
		return nil, c.protocol("ungültige Anfrage für eigene Beiträge")
	}
	if r.TargetsReport() {
		return c.readGameReport(ctx, token, account, r)
	}
	before, err := c.readLeaguePosts(ctx, token, account, r)
	if err != nil {
		return nil, err
	}
	if r.Action == "league-posts" {
		return &before.view, nil
	}
	choice, found := before.selections[r.Ref]
	if !found || choice.action != r.Action {
		return nil, ErrLeaguePostsChanged
	}
	op, kind, _ := strings.Cut(strings.TrimPrefix(r.Action, "league-"), "-")
	text, _ := postCaption(kind, r.Text)
	body := map[string]string{"mode": r.Mode}
	visible := slices.Contains(before.view.Visible, kind)
	if before.view.Guarded {
		body["postRevision"] = strconv.FormatInt(before.revision, 10)
		body["postVisible"] = "0"
		if visible {
			body["postVisible"] = "1"
		}
	}
	path := "/profile?id=" + strconv.FormatInt(before.owner, 10) + "&mode=" + r.Mode + "&tab="
	location := path + "edit#beitraege"
	if op == "add" {
		body["action"], body["caption"] = kind, text
		if kind != "gallery" {
			body["game"] = choice.game
		}
		if visible {
			location = path + "home#pg-" + kind
		}
	} else {
		row := before.rows[choice.id]
		body["entry"] = strconv.FormatInt(choice.id, 10)
		// All types share the same profiles.version([id,caption]) format.
		body["version"] = (LeagueGuestEntry{id: choice.id, Caption: row.caption}).version()
		if op == "edit" {
			if row.caption == text {
				return nil, ErrLeaguePostsChanged
			}
			body["action"], body["caption"] = "editPost", text
		} else {
			body["action"] = "delete"
			location = path + "home#profil"
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var reply struct{ Location string }
	if err := c.call(ctx, http.MethodPost, editorPath, token, body, &reply); err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status >= 400 && api.Status < 500 {
			if api.Status == http.StatusConflict {
				return nil, errors.Join(ErrLeaguePostsChanged, err)
			}
			return nil, err
		}
		return nil, errors.Join(ErrLeaguePostsUnconfirmed, err)
	}
	if reply.Location != location {
		return nil, ErrLeaguePostsUnconfirmed
	}
	after, err := c.readLeaguePosts(ctx, token, account, r)
	if err != nil {
		return nil, errors.Join(ErrLeaguePostsUnconfirmed, err)
	}
	if !before.confirmed(after, choice, op, kind, text) {
		return nil, ErrLeaguePostsUnconfirmed
	}
	return &after.view, nil
}

// A successful write can still be followed by a concurrent profile change.
// Verify the receipt against the same portal capability and private view.
func (s *postsSnapshot) confirmed(after *postsSnapshot, choice postSelection, op, kind, text string) bool {
	if s.owner != after.owner || s.revision != after.revision || s.view.Guarded != after.view.Guarded ||
		!slices.Equal(s.view.Visible, after.view.Visible) ||
		s.historyRef != after.historyRef {
		return false
	}
	var maxID int64
	for id, entry := range s.rows {
		maxID = max(maxID, id)
		next, ok := after.rows[id]
		if id == choice.id {
			if op == "delete" {
				if ok {
					return false
				}
				continue
			}
			entry.caption = text
		}
		if !ok || entry.kind != next.kind || entry.caption != next.caption || entry.at != next.at ||
			entry.removed != next.removed || entry.game != next.game || !maps.Equal(entry.avatar, next.avatar) {
			return false
		}
	}
	switch op {
	case "edit":
		return len(after.rows) == len(s.rows)
	case "delete":
		return len(after.rows) == len(s.rows)-1
	case "add":
		if len(after.rows) != len(s.rows)+1 {
			return false
		}
		for id, entry := range after.rows {
			// New IDs are monotonic even when two saves share a timestamp.
			// A gallery action stores the portal's current outfit at commit.
			if id > maxID && !entry.removed && entry.kind == kind && entry.game == choice.game && entry.caption == text {
				return true
			}
		}
	}
	return false
}
