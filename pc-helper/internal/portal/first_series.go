package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// ErrFirstSeriesNotSent is only returned before handing the single POST to
// the transport. Even a lost or invalid reply may mean it was committed.
var ErrFirstSeriesNotSent = errors.New("Die Best-of-3-Einladung wurde nicht gesendet.")

// ErrFirstSeriesUnavailable includes a refusal or an already open series.
var ErrFirstSeriesUnavailable = errors.New("Diese Best-of-3-Partie ist derzeit nicht verfügbar. Prüfe offene Serien, das Paarlimit und Pflichtduelle im Portal.")

// CreateBestOfThree takes the exact opponent name from authenticated Home.
// Only the league route requires an active ladder when reserving the match.
func (c *Client) CreateBestOfThree(ctx context.Context, token string, request MatchRequest, seeking []Seek) (MatchCreated, error) {
	return c.createFirstSeries(ctx, token, request, seeking, 3, false)
}

// CreateFriendly requires the server to offer an unrated series for the
// selected player. Older servers must reject the write even if the portal
// changes between the preflight and the POST.
func (c *Client) CreateFriendly(ctx context.Context, token string, request MatchRequest, seeking []Seek, bestOf int) (MatchCreated, error) {
	if bestOf != 1 && bestOf != 3 {
		return MatchCreated{}, errors.Join(ErrFirstSeriesNotSent, c.protocol("ungültige Länge des Freundschaftsspiels"))
	}
	return c.createFirstSeries(ctx, token, request, seeking, bestOf, true)
}

func (c *Client) createFirstSeries(ctx context.Context, token string, request MatchRequest, seeking []Seek, bestOf int, friendly bool) (MatchCreated, error) {
	opponent, aliases, err := c.prepareFirstSeries(ctx, token, request, seeking, friendly)
	if err != nil || ctx.Err() != nil {
		return MatchCreated{}, fmt.Errorf("%w: %w", ErrFirstSeriesNotSent, errors.Join(err, ctx.Err()))
	}
	body := map[string]string{
		"mode": request.Mode, "bestOf": strconv.Itoa(bestOf),
		"opponent": opponent, "server": request.Server, "room": request.Room,
	}
	if friendly {
		body["action"], body["kind"], body["opponentName"] = "play-friendly-v1", "friendly", request.Opponent
	} else {
		body["action"], body["kind"] = "play", "regular"
	}
	var reply struct {
		Location string `json:"location"`
	}
	if err := c.callQuery(ctx, http.MethodPost, "/api/client/league/match", nil, token, body, &reply); err != nil {
		return MatchCreated{}, errors.Join(firstSeriesError(err), ctx.Err())
	}
	id, ok := strings.CutPrefix(reply.Location, "/matches/")
	if !ok || !idPattern.MatchString(id) || aliases[id] {
		return MatchCreated{}, c.protocol("die Einladung hat keine eindeutige neue Kennung")
	}
	return MatchCreated{ID: id}, nil
}

func firstSeriesError(err error) error {
	var api *APIError
	if errors.As(err, &api) && (api.Status == http.StatusForbidden || api.Status == http.StatusConflict) {
		return errors.Join(ErrFirstSeriesUnavailable, err)
	}
	return err
}

func (c *Client) prepareFirstSeries(ctx context.Context, token string, r MatchRequest, seeking []Seek, friendly bool) (string, map[string]bool, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if token == "" || strings.ContainsAny(token, " \t\r\n") || (r.Mode != "bng" && r.Mode != "roper") ||
		!linkedName.MatchString(r.Opponent) || strings.Trim(r.Opponent, ".") == "" ||
		serverTexts[r.Server] == "" || !linkedRoom.MatchString(r.Room) || strings.TrimSpace(r.Room) != r.Room {
		return "", nil, c.protocol("ungültige Angaben für eine Einladung")
	}
	id, err := c.leaguePlayerID(ctx, token, r.Opponent, r.Mode, seeking)
	if err != nil {
		return "", nil, err
	}
	// A public page is never authoritative. The authenticated profile must
	// match the number AND the canonical name, even before the first game.
	opponent := strconv.FormatInt(id, 10)
	q := url.Values{"mode": {r.Mode}, "id": {opponent}}
	var profile struct {
		Mode    string
		Private json.RawMessage
		Player  struct {
			ID   int64
			Name string
		}
	}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/profile", q, token, nil, &profile); err != nil {
		return "", nil, err
	}
	if profile.Mode != r.Mode || profile.Player.ID != id || profile.Player.Name != r.Opponent || profile.Private != nil {
		return "", nil, c.protocol("das Gegnerprofil stimmt nicht mit der Auswahl überein")
	}
	q = url.Values{"mode": {r.Mode}, "opponent": {opponent}}
	if friendly {
		q.Set("offer", "friendly-v1")
	}
	var list struct {
		Mode        string
		Invitations []roundSeriesEntry
		Rights      json.RawMessage
		Friendly    friendlyOffer
	}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/match", q, token, nil, &list); err != nil {
		return "", nil, firstSeriesError(err)
	}
	if list.Mode != r.Mode || list.Invitations == nil {
		return "", nil, c.protocol("unvollständige Freigabe der Einladung")
	}
	if friendly {
		// A rated pair limit or a priority pairing does not prevent a friendly.
		if list.Friendly.version != 1 {
			return "", nil, ErrFirstSeriesUnavailable
		}
		if list.Friendly.opponent != id || list.Friendly.name != r.Opponent {
			return "", nil, c.protocol("die Freigabe gehört zu einem anderen Gegner")
		}
	} else {
		var rights struct{ Rated, Priority *bool }
		if json.Unmarshal(list.Rights, &rights) != nil || rights.Rated == nil || rights.Priority == nil {
			return "", nil, c.protocol("unvollständige Freigabe der Best-of-3-Partie")
		}
		if !*rights.Rated || *rights.Priority {
			return "", nil, ErrFirstSeriesUnavailable
		}
	}
	aliases := make(map[string]bool)
	for _, game := range list.Invitations {
		if !game.uniqueOpen(r.Mode, aliases) || game.view() == nil {
			return "", nil, c.protocol("die offenen Serien sind nicht eindeutig")
		}
		if game.PC == id || game.Android == id {
			return "", nil, ErrFirstSeriesUnavailable
		}
	}
	return opponent, aliases, nil
}

// A repeated field must not complete or replace an earlier partial offer.
type friendlyOffer struct {
	version  int
	opponent int64
	name     string
}

func (f *friendlyOffer) UnmarshalJSON(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') || f.version != 0 {
		return ErrProtocol
	}
	fields := map[string]any{"version": &f.version, "opponent": &f.opponent, "name": &f.name}
	for decoder.More() {
		key, err := decoder.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil || decoder.Decode(fields[name]) != nil {
			return ErrProtocol
		}
		delete(fields, name)
	}
	if len(fields) != 0 || f.version < 1 {
		return ErrProtocol
	}
	return nil
}

// The league JSON API only looks up players by number. Read one public
// profile on the configured origin, without a token, cookies or redirects.
// Never open any URL supplied by the response.
func (c *Client) publicProfileHint(ctx context.Context, r MatchRequest) (int64, error) {
	address := *c.base
	address.Path = "/players/" + r.Opponent
	address.RawPath = "/players/" + url.PathEscape(r.Opponent)
	address.RawQuery = url.Values{"mode": {r.Mode}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "text/html")
	anonymous := *c.http
	anonymous.Jar = nil
	res, err := anonymous.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrNetwork, err)
	}
	defer res.Body.Close()
	// This request carried no session. A refusal cannot expire the user's
	// authenticated API token.
	if res.StatusCode == http.StatusUnauthorized {
		return 0, c.protocol("die öffentliche Profilseite ist nicht frei lesbar")
	}
	if res.StatusCode != http.StatusOK {
		return 0, &APIError{Status: res.StatusCode, Retryable: retryableStatus(res.StatusCode)}
	}
	const limit = 1 << 20
	kind, params, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || kind != "text/html" || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") ||
		res.ContentLength > limit {
		return 0, c.protocol("unbekanntes Format der öffentlichen Profilseite")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrNetwork, err)
	}
	if len(data) > limit || !bytes.HasSuffix(bytes.TrimSpace(data), []byte("</body></html>")) {
		return 0, c.protocol("unvollständige oder zu große Profilseite")
	}
	if id := firstSeriesProfileID(data, r); id > 0 {
		return id, nil
	}
	return 0, c.protocol("keine eindeutige Spielerkennung im öffentlichen Profil")
}

// Match only the mode selector emitted by league/profiles.cjs. A page may
// contain unrelated player links in results, trophies and guestbook posts.
var firstSeriesLink = regexp.MustCompile(`^<a href="/profile\?id=([1-9][0-9]{0,15})&amp;mode=(bng|roper)&amp;tab=home#profil"( aria-current="page")?>(BnG|Roper)</a>`)

// The live portal ends the anonymous profile head with this empty element.
// Check the literal markup only. Never load /live.js or use its attributes.
var firstSeriesGuestScript = regexp.MustCompile(`^<script defer src="/live\.js" data-session="guest" data-view="[A-Za-z0-9_-]{24}" data-poll="30" data-time="[0-9]{13}">$`)

func firstSeriesProfileID(data []byte, r MatchRequest) int64 {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict, d.AutoClose, d.Entity = false, xml.HTMLAutoClose, xml.HTMLEntity
	var name, links string
	var inHead, pastHead bool
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0
		}
		if end, ok := token.(xml.EndElement); ok && end.Name.Local == "head" {
			inHead, pastHead = false, true
		}
		tag, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch tag.Name.Local {
		case "head":
			if inHead || pastHead {
				return 0
			}
			inHead = true
		case "body":
			inHead, pastHead = false, true
		case "script":
			end := d.InputOffset()
			start := bytes.LastIndexByte(data[:end], '<')
			if !inHead || start < 0 || !firstSeriesGuestScript.Match(data[start:end]) ||
				!bytes.HasPrefix(data[end:], []byte("</script></head>")) {
				return 0
			}
		case "template", "style", "textarea":
			return 0
		case "nav", "h1":
			var player, selector, label bool
			for _, a := range tag.Attr {
				player = player || a.Name.Local == "id" && a.Value == "player-title"
				selector = selector || a.Name.Local == "class" && a.Value == "pg-switch"
				label = label || a.Name.Local == "aria-label" && a.Value == "Spielmodus"
			}
			if tag.Name.Local == "h1" && player {
				if name != "" || d.DecodeElement(&name, &tag) != nil || name != r.Opponent {
					return 0
				}
			}
			if tag.Name.Local == "nav" && selector {
				var nav struct {
					Body string `xml:",innerxml"`
				}
				if !label || links != "" || d.DecodeElement(&nav, &tag) != nil || nav.Body == "" {
					return 0
				}
				links = nav.Body
			}
		}
	}
	var id int64
	seen := make(map[string]bool)
	links = strings.TrimSpace(links)
	for links != "" {
		m := firstSeriesLink.FindStringSubmatch(links)
		if m == nil || seen[m[2]] || (m[3] != "") != (m[2] == r.Mode) || !strings.EqualFold(m[2], m[4]) {
			return 0
		}
		n, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || n >= 1<<53 || id != 0 && id != n {
			return 0
		}
		id, seen[m[2]] = n, true
		links = strings.TrimSpace(links[len(m[0]):])
	}
	if name != r.Opponent || !seen[r.Mode] {
		return 0
	}
	return id
}
