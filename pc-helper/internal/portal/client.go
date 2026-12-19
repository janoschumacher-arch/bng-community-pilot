// Package portal speaks the helper API of the BnG-Pilot portal: it exchanges
// the access code for a session token, lists the player's matches and sends
// the report of a round.
package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/w2file"
)

// DefaultPortal is only used in local test mode.
const DefaultPortal = "http://127.0.0.1:8788"

// States and roles of a match as the portal reports them.
const (
	StatePaired   = "paired"
	StateReported = "reported"
	RoleGuest     = "guest"
	RoleHost      = "host"
)

// ErrNetwork means the portal could not be reached at all.
var ErrNetwork = errors.New("das Portal ist nicht erreichbar")

// ErrProtocol means the portal answered, but not in the expected form.
var ErrProtocol = errors.New("das Portal hat unerwartet geantwortet")

// APIError is an answer of the portal with an error status.
type APIError struct {
	Status     int
	Message    string        // what the portal said; safe to show
	Retryable  bool          // worth repeating later
	RetryAfter time.Duration // what the portal asked to wait, when it said so
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("das Portal hat abgelehnt (%d): %s", e.Status, e.Message)
	}
	return fmt.Sprintf("das Portal hat mit Status %d geantwortet", e.Status)
}

// retryableStatus reports which answers are worth repeating later: rate
// limits, server errors and everything unusual. Other 4xx answers are final.
func retryableStatus(status int) bool {
	return status == http.StatusTooManyRequests || status >= 500 ||
		status >= 300 && status < 400 || status < 200
}

// Client talks to one portal. Credentials and tokens only ever go to its base
// address.
type Client struct {
	base   *url.URL
	portal string
	http   *http.Client
	home   homeLimit
}

// NewClient accepts an HTTPS address, or plain HTTP for a loopback address
// as the local development portal uses.
func NewClient(address string) (*Client, error) {
	if strings.TrimSpace(address) == "" {
		return nil, errors.New("Keine Portaladresse angegeben.")
	}
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return nil, fmt.Errorf("Die Portaladresse %q ist ungültig.", address)
	}
	host := parsed.Hostname()
	switch {
	case parsed.Scheme != "https" && parsed.Scheme != "http":
		return nil, fmt.Errorf("Die Portaladresse %q muss mit https:// beginnen.", address)
	case parsed.Scheme == "http" && !isLoopback(host):
		return nil, fmt.Errorf("Zugangscode und Token dürfen nur über HTTPS gesendet werden; http:// ist nur "+
			"für eine lokale Entwicklung unter 127.0.0.1 oder localhost erlaubt (%q).", address)
	case parsed.User != nil:
		return nil, fmt.Errorf("Die Portaladresse %q darf keinen Benutzernamen enthalten.", address)
	case host == "":
		return nil, fmt.Errorf("Die Portaladresse %q nennt keinen Rechner.", address)
	case (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "":
		return nil, fmt.Errorf("Die Portaladresse %q darf nur aus Protokoll und Rechner bestehen.", address)
	}
	base := *parsed
	base.Path, base.RawQuery, base.Fragment = "", "", ""
	base.Host = parsed.Host
	if base.Path == "" {
		base.Path = "/"
	}
	return &Client{base: &base, portal: strings.TrimRight(parsed.String(), "/"), http: &http.Client{
		Timeout: 20 * time.Second,
		// The helper only ever talks to the configured portal itself.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Portal is the normalized address of the portal.
func (c *Client) Portal() string { return c.portal }

type tokenRequest struct {
	AccessCode string `json:"accessCode"`
}

type tokenAnswer struct {
	Token string `json:"token"`
}

// Token exchanges the personal access code for a session token. The code
// travels in the request body only.
func (c *Client) Token(ctx context.Context, accessCode string) (string, error) {
	answer := tokenAnswer{}
	if err := c.call(ctx, "POST", "/api/token", "", tokenRequest{AccessCode: accessCode}, &answer); err != nil {
		return "", err
	}
	if answer.Token == "" {
		return "", c.protocol("die Anmeldung ergab kein Sitzungstoken")
	}
	return answer.Token, nil
}

// Mine is the answer of GET /api/matches/mine.
type Mine struct {
	Player  string  `json:"player"`
	Matches []Match `json:"matches"`
}

// Match is one entry of the player's match list.
type Match struct {
	Friendly   bool       `json:"friendly,omitempty"`
	Tournament bool       `json:"tournament,omitempty"`
	ID         string     `json:"id"`
	Game       string     `json:"game"`
	Mode       string     `json:"mode"`
	State      string     `json:"state"`
	Server     string     `json:"server"`
	Room       string     `json:"room"`
	Opponent   string     `json:"opponent"` // the invited guest
	Host       string     `json:"host"`     // the host of the match
	Winner     *string    `json:"winner"`
	Seconds    *int       `json:"seconds"`
	PCWinner   *string    `json:"pcWinner"`
	PCSeconds  *int       `json:"pcSeconds"`
	Expires    time.Time  `json:"expires"`
	Role       string     `json:"role"`      // this account's side: guest or host
	AppPaired  bool       `json:"appPaired"` // the Android app is paired and reports
	HostState  *string    `json:"hostState"`
	HostUntil  *time.Time `json:"hostUntil"`
	Actions    []string   `json:"actions"`

	// The portal issues this reference to the Go controller, not the WebView.
	DecisionRef string `json:"-"`

	present       map[string]struct{}
	appPairedNull bool
}

// An omitted reference means an older portal. A present but invalid or
// repeated reference must never turn a checked decision into a legacy one.
type decisionRefField string

func (r *decisionRefField) UnmarshalJSON(data []byte) error {
	var value string
	if *r != "" || json.Unmarshal(data, &value) != nil || !gameRef.MatchString(value) {
		return ErrProtocol
	}
	*r = decisionRefField(value)
	return nil
}

// UnmarshalJSON records field presence for Home's strict contract. Mine uses
// the same DTO but deliberately does not validate this Home-only metadata.
func (m *Match) UnmarshalJSON(content []byte) error {
	type plainMatch Match
	var wire struct {
		plainMatch
		Ref decisionRefField `json:"decisionRef"`
	}
	if err := json.Unmarshal(content, &wire); err != nil {
		return err
	}
	decoded := wire.plainMatch
	decoded.DecisionRef = string(wire.Ref)
	fields, err := jsonFields(content)
	if err != nil {
		return err
	}
	decoded.present = make(map[string]struct{}, len(fields))
	for name := range fields {
		if name != "decisionRef" && strings.EqualFold(name, "decisionRef") {
			return ErrProtocol
		}
		if name != "friendly" && strings.EqualFold(name, "friendly") {
			return ErrProtocol
		}
		decoded.present[name] = struct{}{}
	}
	// A friendly flag is descriptive only. It never grants an action.
	if decoded.Friendly && decoded.Tournament {
		return ErrProtocol
	}
	if raw, ok := fields["appPaired"]; ok {
		decoded.appPairedNull = bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
	}
	*m = Match(decoded)
	return nil
}

func jsonFields(content []byte) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(content, &fields); err != nil {
		return nil, err
	}
	return fields, nil
}

type Receipt struct {
	Status string `json:"status"`
	Lease  string `json:"lease,omitempty"`
}

// Mine lists the matches of the token's player.
func (c *Client) Mine(ctx context.Context, token string) (Mine, error) {
	mine := Mine{}
	if err := c.call(ctx, http.MethodGet, "/api/matches/mine", token, nil, &mine); err != nil {
		return Mine{}, err
	}
	if mine.Player == "" || mine.Matches == nil {
		return Mine{}, c.protocol("die Begegnungsliste hat eine unbekannte Form")
	}
	return mine, nil
}

// PCReport sends the result of one round for a match. The match ID is part of
// the path; winner is pc, android or draw.
func (c *Client) PCReport(ctx context.Context, token, matchID string, report w2file.Report) (Receipt, error) {
	if !idPattern.MatchString(matchID) {
		return Receipt{}, errors.New("Die Begegnungskennung ist ungültig.")
	}
	confirmed := Receipt{}
	if err := c.call(ctx, http.MethodPost, "/api/matches/"+url.PathEscape(matchID)+"/pc-report", token, report, &confirmed); err != nil {
		return Receipt{}, err
	}
	switch confirmed.Status {
	case "pc-reported", "reported", "confirmed":
		return confirmed, nil
	default:
		return Receipt{}, c.protocol("die Quittung der Meldung hat eine unbekannte Form")
	}
}

// call sends one JSON request and sorts the answers: a success decodes body,
// an error status becomes an APIError, anything else is a failure to retry.
func (c *Client) call(ctx context.Context, method, path, token string, payload any, answer any) error {
	return c.callQuery(ctx, method, path, nil, token, payload, answer)
}

func (c *Client) callQuery(ctx context.Context, method, path string, query url.Values, token string, payload any, answer any) error {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	address := *c.base
	decodedPath, err := url.PathUnescape(path)
	if err != nil {
		return c.protocol("der Anfragepfad ist ungültig")
	}
	address.Path = decodedPath
	address.RawPath = path
	address.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, method, address.String(), body)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := c.http.Do(request)
	if err != nil {
		// Transport errors may quote the address; it holds no secret.
		return fmt.Errorf("%w: %v", ErrNetwork, err)
	}
	defer response.Body.Close()
	const maxResponseSize = 1 << 20
	content, err := io.ReadAll(io.LimitReader(response.Body, maxResponseSize+1))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNetwork, err)
	}
	if len(content) > maxResponseSize {
		return c.protocol("die Antwort des Portals ist zu groß")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		api := &APIError{Status: response.StatusCode, Retryable: retryableStatus(response.StatusCode)}
		var failure struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(content, &failure) == nil && failure.Error != "" {
			api.Message = failure.Error
		}
		api.RetryAfter = retryDelay(strings.TrimSpace(response.Header.Get("Retry-After")), time.Now())
		return api
	}
	if answer == nil {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	if err := decoder.Decode(answer); err != nil {
		return c.protocol("die Antwort des Portals ist nicht lesbar")
	}
	var additional any
	if err := decoder.Decode(&additional); err != io.EOF {
		return c.protocol("die Antwort des Portals enthält zusätzliche Daten")
	}
	return nil
}

func retryDelay(value string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseUint(value, 10, 63); err == nil {
		const maximum = 1<<63 - 1
		if seconds > maximum/uint64(time.Second) {
			return maximum
		}
		return time.Duration(seconds) * time.Second
	}
	if until, err := http.ParseTime(value); err == nil && until.After(now) {
		return until.Sub(now)
	}
	return 0
}

func (c *Client) protocol(what string) error {
	return fmt.Errorf("%w: %s", ErrProtocol, what)
}
