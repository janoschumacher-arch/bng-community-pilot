package portal

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrLeagueDesignChanged     = errors.New("Das Ligaprofil hat sich geändert. Öffne die Bearbeitung erneut.")
	ErrLeagueDesignUnconfirmed = errors.New("Die Profiländerung ist nicht bestätigt. Prüfe das Profil vor einem weiteren Versuch.")
)

// LeagueDesign is shared by both modes. An explicit empty order hides all
// sections while retaining their contents, including the private biography.
type LeagueDesign struct {
	Motto  string   `json:"motto"`
	Bio    string   `json:"bio"`
	Banner string   `json:"banner"`
	Accent string   `json:"accent"`
	Order  []string `json:"order"`
	// nil keeps the existing pins. [] explicitly removes every pin.
	Pins []string `json:"pins,omitzero"`
}

// LeagueEditor is private. Only return it directly to the editor command.
// A public profile must never be constructed from this view.
type LeagueEditor struct {
	Name    string            `json:"name"`
	Mode    string            `json:"mode"`
	Ref     string            `json:"ref"`
	Design  LeagueDesign      `json:"design"`
	Pins    []string          `json:"pins"`
	Choices []LeaguePinChoice `json:"choices,omitzero"`
}

func ValidDesignRef(s string) bool { return gameRef.MatchString(s) }

var designSections = [...]string{"about", "gallery", "favorite", "report", "guest"}

// profiles.textField normalizes line endings before measuring Unicode code
// points, then trims whitespace. Empty fields are intentional deletions.
func designText(s string, limit int) (string, bool) {
	if len(s) > limit*4 || !utf8.ValidString(s) {
		return "", false
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	if utf8.RuneCountInString(s) > limit || leagueControl.MatchString(s) {
		return "", false
	}
	return strings.TrimFunc(s, func(r rune) bool { return r == '\ufeff' || unicode.IsSpace(r) }), true
}

func NormalizeLeagueDesign(d LeagueDesign) (LeagueDesign, bool) {
	if d.Banner != "coast" && d.Banner != "dusk" && d.Banner != "polar" ||
		d.Accent != "honey" && d.Accent != "mint" && d.Accent != "rose" && d.Accent != "blue" ||
		d.Order == nil || len(d.Order) > len(designSections) {
		return LeagueDesign{}, false
	}
	for i, section := range d.Order {
		if !slices.Contains(designSections[:], section) || slices.Contains(d.Order[:i], section) {
			return LeagueDesign{}, false
		}
	}
	if len(d.Pins) > 3 {
		return LeagueDesign{}, false
	}
	for i, ref := range d.Pins {
		if !ValidDesignRef(ref) || slices.Contains(d.Pins[:i], ref) {
			return LeagueDesign{}, false
		}
	}
	var mottoOK, bioOK bool
	d.Motto, mottoOK = designText(d.Motto, 64)
	d.Bio, bioOK = designText(d.Bio, 350)
	if !mottoOK || !bioOK {
		return LeagueDesign{}, false
	}
	d.Order = slices.Clone(d.Order)
	d.Pins = slices.Clone(d.Pins)
	return d, true
}

// Equal compares the texts, theme, visible sections and ordered selections.
func (d LeagueDesign) Equal(other LeagueDesign) bool {
	return d.Banner == other.Banner && d.Accent == other.Accent &&
		d.Motto == other.Motto && d.Bio == other.Bio && slices.Equal(d.Order, other.Order) &&
		(d.Pins == nil) == (other.Pins == nil) && slices.Equal(d.Pins, other.Pins)
}

type leagueEditorSnapshot struct {
	view            LeagueEditor
	owner, revision int64
	keys            [3]string
	choices         map[string]string
}

const editorPath = "/api/client/league/profile"

// LeagueEditor explicitly requests the authenticated player's own current
// settings. Avoid preview, draft and target parameters on this private route.
func (c *Client) LeagueEditor(ctx context.Context, token, account, mode string) (*LeagueEditor, error) {
	s, err := c.readLeagueEditor(ctx, token, account, mode)
	if err != nil {
		return nil, err
	}
	return &s.view, nil
}

func (c *Client) readLeagueEditor(ctx context.Context, token, account, mode string) (*leagueEditorSnapshot, error) {
	if token == "" || strings.ContainsAny(token, " \t\r\n") || !profileName(account) || mode != "bng" && mode != "roper" {
		return nil, c.protocol("ungültige Anfrage zur Profilgestaltung")
	}
	var p struct {
		Player struct {
			ID   int64
			Name string
		}
		Mode, Banner, Accent string
		Motto                *string
		Order                []string
		Bio                  json.RawMessage
		Private              struct {
			Revision *int64
			Bio      *string
		}
		Pins, Items []leagueAwardReply
	}
	if err := c.callQuery(ctx, http.MethodGet, editorPath, url.Values{"mode": {mode}}, token, nil, &p); err != nil {
		return nil, err
	}
	if p.Mode != mode || p.Player.Name != account || p.Player.ID <= 0 || p.Player.ID >= 1<<53 ||
		p.Private.Revision == nil || *p.Private.Revision < 0 || *p.Private.Revision >= 1<<53 ||
		p.Motto == nil || p.Private.Bio == nil || p.Pins == nil || len(p.Pins) > 3 {
		return nil, c.protocol("das eigene Ligaprofil ist unvollständig oder passt nicht zur Anmeldung")
	}
	design, ok := NormalizeLeagueDesign(LeagueDesign{
		Motto: *p.Motto, Bio: *p.Private.Bio, Banner: p.Banner, Accent: p.Accent, Order: p.Order,
	})
	if !ok || design.Bio != *p.Private.Bio || design.Motto != *p.Motto {
		return nil, c.protocol("die gespeicherte Profilgestaltung ist ungültig")
	}
	var bio *string
	if slices.Contains(design.Order, "about") {
		if json.Unmarshal(p.Bio, &bio) != nil || bio == nil || *bio != design.Bio {
			return nil, c.protocol("die sichtbare Profilbeschreibung stimmt nicht überein")
		}
	} else if p.Bio != nil {
		return nil, c.protocol("die Sichtbarkeit der Profilbeschreibung ist nicht eindeutig")
	}

	s := &leagueEditorSnapshot{owner: p.Player.ID, revision: *p.Private.Revision,
		view: LeagueEditor{Name: account, Mode: mode, Design: design, Pins: make([]string, len(p.Pins))}}
	// pins is the ordered cross-mode list. items would silently drop awards
	// belonging to the other mode. Empty slots aren't included by the API.
	for i, pin := range p.Pins {
		title, valid := designText(pin.Title, 240)
		if !valid || title == "" || title != pin.Title || pin.Key == "" || len(pin.Key) > 128 ||
			strings.IndexFunc(pin.Key, func(r rune) bool { return r < '!' || r > '~' }) >= 0 ||
			slices.Contains(s.keys[:i], pin.Key) {
			return nil, c.protocol("die angehefteten Erfolge sind nicht eindeutig")
		}
		s.keys[i], s.view.Pins[i] = pin.Key, title
	}
	if !s.pinChoices(token, p.Items, p.Pins) {
		return nil, c.protocol("die Auswahl der Erfolge ist nicht eindeutig")
	}
	s.view.Ref = designRef(token, "bngpilot/league-design/v2", mode, account, s.owner, s.revision, s.view.Design, p.Pins)
	if s.view.Ref == "" {
		return nil, c.protocol("die Profilgestaltung konnte nicht zugeordnet werden")
	}
	return s, nil
}

func designRef(token string, fields ...any) string {
	mac := hmac.New(sha256.New, []byte(token))
	if err := json.NewEncoder(mac).Encode(fields); err != nil {
		return ""
	}
	return hex.EncodeToString(mac.Sum(nil))
}

// SaveLeagueDesign uses the revision and pin keys only from a fresh authenticated
// read. profiles.put also clears any browser draft, so avoid no-op writes.
func (c *Client) SaveLeagueDesign(ctx context.Context, token, account, mode, ref string, design LeagueDesign) (*LeagueEditor, error) {
	next, valid := NormalizeLeagueDesign(design)
	if !valid || !ValidDesignRef(ref) {
		return nil, c.protocol("ungültige Änderung des Ligaprofils")
	}
	before, err := c.readLeagueEditor(ctx, token, account, mode)
	if err != nil {
		return nil, err
	}
	selected := before.keys
	if next.Pins == nil {
		next.Pins = before.view.Design.Pins
	} else {
		if before.choices == nil {
			return nil, ErrLeagueDesignChanged
		}
		selected = [3]string{}
		for i, pin := range next.Pins {
			key, ok := before.choices[pin]
			if !ok {
				return nil, ErrLeagueDesignChanged
			}
			selected[i] = key
		}
	}
	if !hmac.Equal([]byte(before.view.Ref), []byte(ref)) || before.revision == 1<<53-1 || before.view.Design.Equal(next) {
		return nil, ErrLeagueDesignChanged
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	body := map[string]string{
		"action": "save", "mode": mode, "revision": strconv.FormatInt(before.revision, 10),
		"motto": next.Motto, "bio": next.Bio, "banner": next.Banner, "accent": next.Accent,
		"pin1": selected[0], "pin2": selected[1], "pin3": selected[2],
	}
	for _, k := range designSections {
		body[k] = strconv.Itoa(slices.Index(next.Order, k) + 1)
	}
	var reply struct{ Location string }
	if err := c.call(ctx, http.MethodPost, editorPath, token, body, &reply); err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status >= 400 && api.Status < 500 {
			if api.Status == http.StatusConflict {
				return nil, errors.Join(ErrLeagueDesignChanged, err)
			}
			return nil, err
		}
		return nil, errors.Join(ErrLeagueDesignUnconfirmed, err)
	}
	want := "/profile?id=" + strconv.FormatInt(before.owner, 10) + "&mode=" + mode + "&tab=home&saved=1#profil"
	if reply.Location != want {
		return nil, errors.Join(ErrLeagueDesignUnconfirmed, c.protocol("unerwartete Profilbestätigung"))
	}
	after, err := c.readLeagueEditor(ctx, token, account, mode)
	if err != nil {
		return nil, errors.Join(ErrLeagueDesignUnconfirmed, err)
	}
	if after.owner != before.owner || after.revision != before.revision+1 || after.keys != selected || !after.view.Design.Equal(next) {
		return nil, ErrLeagueDesignUnconfirmed
	}
	return &after.view, nil
}
