package portal

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrLeagueGuestChanged     = errors.New("Das Gästebuch hat sich geändert. Lade das Liga-Profil erneut.")
	ErrLeagueGuestUnconfirmed = errors.New("Der Eintrag ist nicht bestätigt. Prüfe das Gästebuch vor einem weiteren Versuch.")
)

type LeagueGuestEntry struct {
	Name      string `json:"name"`
	At        int64  `json:"at"`
	Caption   string `json:"caption"`
	EditRef   string `json:"editRef,omitempty"`
	DeleteRef string `json:"deleteRef,omitempty"`
	id        int64  // Only for Go's fresh selection and read-back checks.
}

type LeagueGuestbook struct {
	Entries []LeagueGuestEntry `json:"entries"`
	Ref     string             `json:"ref,omitempty"`

	// Only Go uses the authenticated identifiers and the last two IDs from
	// this visitor. The public view exposes neither IDs nor private posts.
	owner, viewer, last, previous int64
	latest                        string
	postIDs                       map[int64]bool
}

func ValidGuestRef(ref string) bool { return gameRef.MatchString(ref) }

// GuestCaption follows profiles.textField. Normalize line endings, count Unicode
// code points before trimming, and reject controls and directional overrides.
func GuestCaption(s string) (string, bool) {
	if len(s) > 4*240 || !utf8.ValidString(s) {
		return "", false
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	if utf8.RuneCountInString(s) > 240 || leagueControl.MatchString(s) {
		return "", false
	}
	s = strings.TrimFunc(s, func(r rune) bool { return r == '\ufeff' || unicode.IsSpace(r) })
	return s, s != ""
}

const guestLimit = 100

// No display order, hidden book, missing posts or ambiguous author data:
// leave the rest of the profile usable, without disclosing or enabling posts.
func (p leagueProfileReply) guestbook(token, account string, viewer int64, page int, rivals bool) *LeagueGuestbook {
	if !slices.Contains(p.Order, "guest") {
		return nil
	}
	var posts []struct {
		ID, Author, At      int64
		Kind, Name, Caption string
		Removed             *bool
		Game, Avatar        json.RawMessage
	}
	if json.Unmarshal(p.Posts, &posts) != nil || posts == nil {
		return nil
	}
	book := &LeagueGuestbook{owner: p.Player.ID, viewer: viewer, Entries: []LeagueGuestEntry{}, postIDs: make(map[int64]bool)}
	names := map[int64]string{book.owner: p.Player.Name}
	ids := map[string]int64{strings.ToLower(p.Player.Name): book.owner}
	if viewer != 0 {
		names[viewer], ids[strings.ToLower(account)] = account, viewer
	}
	for _, post := range posts {
		// All profile blocks share the same entry numbers. A repeated ID
		// cannot safely select a greeting even if the other row is a report.
		if post.Kind == "" || book.postIDs[post.ID] {
			return nil
		}
		if post.ID != 0 {
			book.postIDs[post.ID] = true
		}
		if post.Kind != "guest" {
			continue
		}
		name := strings.ToLower(post.Name)
		text, ok := GuestCaption(post.Caption)
		if len(book.Entries) >= guestLimit || !ok || text != post.Caption ||
			post.ID < 1 || post.ID >= 1<<53 || post.At < 1 || post.At > 8640000000000000 ||
			post.Removed == nil || *post.Removed || post.Game != nil || post.Avatar != nil && string(post.Avatar) != "null" ||
			post.Author < 1 || post.Author >= 1<<53 || post.Author == book.owner || !profileName(post.Name) ||
			names[post.Author] != "" && names[post.Author] != post.Name || ids[name] != 0 && ids[name] != post.Author {
			return nil
		}
		names[post.Author], ids[name] = post.Name, post.Author
		entry := LeagueGuestEntry{Name: post.Name, At: post.At, Caption: text, id: post.ID}
		// The portal accepts numeric selectors of at most fifteen digits.
		// An owner may remove greetings, but only the writer may edit one.
		if post.ID < 1e15 && (viewer == 0 && account == p.Player.Name || viewer == post.Author) {
			changeRef := func(action string) string {
				return guestRef(token, "bngpilot/league-guest-entry/v1", action, p.Mode, page, rivals,
					viewer, account, book.owner, p.Player.Name, post.ID, post.Author, post.Name, post.At, text)
			}
			entry.DeleteRef = changeRef("delete")
			if viewer == post.Author {
				entry.EditRef = changeRef("editPost")
			}
		}
		book.Entries = append(book.Entries, entry)
		// lastGuest compares MAX(id), not the first row ordered by timestamp.
		if post.Author == viewer {
			if post.ID > book.last {
				book.previous, book.last, book.latest = book.last, post.ID, text
			} else {
				book.previous = max(book.previous, post.ID)
			}
		}
	}
	// profiles.numeric accepts at most fifteen decimal digits for target.
	if viewer != 0 && len(book.Entries) < guestLimit && book.owner < 1e15 {
		book.Ref = guestRef(token, "bngpilot/league-guest/v1", p.Mode, page, rivals, viewer, account, book.owner, p.Player.Name, book.last)
	}
	return book
}

func guestRef(token string, fields ...any) string {
	mac := hmac.New(sha256.New, []byte(token))
	if err := json.NewEncoder(mac).Encode(fields); err != nil {
		return ""
	}
	return hex.EncodeToString(mac.Sum(nil))
}

// Rebuild the exact public view before sending one explicit greeting. The
// server checks last inside its transaction, covering simultaneous clicks.
func (c *Client) LeagueGuest(ctx context.Context, token, account, name, mode, ref, caption string, page int, rivals bool) (*LeagueProfile, error) {
	text, ok := GuestCaption(caption)
	if !ok || !ValidGuestRef(ref) || strings.EqualFold(account, name) {
		return nil, c.protocol("ungültiger Gästebucheintrag")
	}
	before, err := c.leagueProfile(ctx, token, account, name, mode, page, rivals, nil)
	if err != nil {
		return nil, err
	}
	book := before.Guestbook
	if book == nil || !hmac.Equal([]byte(book.Ref), []byte(ref)) {
		return nil, ErrLeagueGuestChanged
	}
	target := strconv.FormatInt(book.owner, 10)
	body := map[string]string{"action": "guest", "mode": mode, "target": target, "last": strconv.FormatInt(book.last, 10), "caption": text}
	after, err := c.postGuest(ctx, token, account, before, body, "/profile?id="+target+"&mode="+mode+"&tab=home#pg-guest")
	if err != nil {
		return nil, err
	}
	got := after.Guestbook
	if got.last <= book.last || got.previous != book.last || got.latest != text {
		return nil, ErrLeagueGuestUnconfirmed
	}
	return after, nil
}

// A write is sent exactly once. An acknowledgement is useful only if the
// authenticated visitor can still read the same guestbook afterwards.
func (c *Client) postGuest(ctx context.Context, token, account string, before *LeagueProfile, body map[string]string, location string) (*LeagueProfile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var reply struct{ Location string }
	if err := c.call(ctx, http.MethodPost, "/api/client/league/profile", token, body, &reply); err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status >= 400 && api.Status < 500 {
			return nil, err
		}
		return nil, errors.Join(ErrLeagueGuestUnconfirmed, err)
	}
	if reply.Location != location {
		return nil, errors.Join(ErrLeagueGuestUnconfirmed, c.protocol("unerwartete Bestätigung des Gästebucheintrags"))
	}
	after, err := c.leagueProfile(ctx, token, account, before.Name, before.Mode, before.History.Page, before.Rivals, nil)
	if err != nil {
		return nil, errors.Join(ErrLeagueGuestUnconfirmed, err)
	}
	got, book := after.Guestbook, before.Guestbook
	if got == nil || got.viewer != book.viewer || got.owner != book.owner {
		return nil, ErrLeagueGuestUnconfirmed
	}
	return after, nil
}
