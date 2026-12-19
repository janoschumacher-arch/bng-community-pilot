package portal

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// profiles.cjs uses JSON.stringify([row.id,row.caption]). A validated
// caption cannot contain ASCII controls other than tab and newline.
// Keep HTML characters, U+2028 and U+2029 literal as JavaScript does.
var guestEscapes = strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\t", "\\t", "\n", "\\n")

func (e LeagueGuestEntry) version() string {
	raw := "[" + strconv.FormatInt(e.id, 10) + ",\"" + guestEscapes.Replace(e.Caption) + "\"]"
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// Only entries that the viewer could act on in the selected public profile
// have a matching reference. The controller never supplies a post number.
func (c *Client) ChangeLeagueGuest(ctx context.Context, token, account, name, mode, action, ref, caption string, page int, rivals bool) (*LeagueProfile, error) {
	edit := action == "editPost"
	if !ValidGuestRef(ref) || (action != "delete" && !edit) ||
		(edit && strings.EqualFold(account, name)) || (!edit && caption != "") {
		return nil, c.protocol("ungültige Gästebuchaktion")
	}
	if edit {
		var valid bool
		caption, valid = GuestCaption(caption)
		if !valid {
			return nil, c.protocol("ungültiger Gästebucheintrag")
		}
	}
	before, err := c.leagueProfile(ctx, token, account, name, mode, page, rivals, nil)
	if err != nil {
		return nil, err
	}
	book := before.Guestbook
	if book == nil {
		return nil, ErrLeagueGuestChanged
	}
	var selected LeagueGuestEntry
	for _, entry := range book.Entries {
		want := entry.DeleteRef
		if edit {
			want = entry.EditRef
		}
		if hmac.Equal([]byte(want), []byte(ref)) {
			selected = entry
			break
		}
	}
	if selected.id == 0 || edit && selected.Caption == caption {
		return nil, ErrLeagueGuestChanged
	}

	// The server checks this version against the text inside its write
	// transaction, including a concurrent change in the same millisecond.
	body := map[string]string{"action": action, "mode": mode,
		"entry": strconv.FormatInt(selected.id, 10), "version": selected.version()}
	location := "/profile?id=" + strconv.FormatInt(book.owner, 10) + "&mode=" + mode + "&tab=home#profil"
	if edit {
		body["caption"] = caption
		// Edits return a link to the author's management page, even though
		// the entry and the fresh read belong to another player's profile.
		location = "/profile?id=" + strconv.FormatInt(book.viewer, 10) + "&mode=" + mode + "&tab=edit#beitraege"
	}
	after, err := c.postGuest(ctx, token, account, before, body, location)
	if err != nil {
		return nil, err
	}
	if !edit {
		if after.Guestbook.postIDs[selected.id] {
			return nil, ErrLeagueGuestUnconfirmed
		}
		return after, nil
	}
	for _, entry := range after.Guestbook.Entries {
		if entry.id == selected.id && entry.Name == account && entry.At == selected.At && entry.Caption == caption && entry.EditRef != "" {
			return after, nil
		}
	}
	return nil, ErrLeagueGuestUnconfirmed
}
