package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ClientAPIVersion is the version of the personal JSON client API implemented
// by this adapter. A different version is a protocol error, not a partial Home.
const ClientAPIVersion = 1

// Host presence states accepted by the personal client API.
const (
	PresenceWaiting = "waiting"
	PresencePlaying = "playing"
	PresenceClosed  = "closed"
)

// Decisions a guest can send for one of their matches.
const (
	DecisionConfirm = "confirm"
	DecisionDispute = "dispute"
	DecisionCancel  = "cancel"
)

// Home is the answer of GET /api/client/home. Lists required by the contract
// remain non-nil, including when empty; OwnSeek is nil when there is no search.
type Home struct {
	Player          string   `json:"player"`
	ClientAPI       int      `json:"clientApi"`
	Matches         []Match  `json:"matches"`
	Opponents       []string `json:"opponents"`
	OwnSeek         *Seek    `json:"ownSeek"`
	OwnSeekRevision string   `json:"ownSeekRevision,omitempty"`
	OwnSeekChange   string   `json:"ownSeekChange,omitempty"`
	Seeking         []Seek   `json:"seeking"`
	Hosts           []Host   `json:"hosts"`

	present map[string]struct{}
}

// UnmarshalJSON records required nullable fields such as ownSeek separately
// from their value, so a missing key is not mistaken for an explicit null.
func (h *Home) UnmarshalJSON(content []byte) error {
	type plainHome Home
	decoded := plainHome{}
	if err := json.Unmarshal(content, &decoded); err != nil {
		return err
	}
	fields, err := jsonFields(content)
	if err != nil {
		return err
	}
	decoded.present = make(map[string]struct{}, len(fields))
	for name := range fields {
		decoded.present[name] = struct{}{}
	}
	*h = Home(decoded)
	return nil
}

// Seek describes a lobby search. Public entries additionally contain Player
// and Name. Renewed is the portal's Unix timestamp in milliseconds. A missing
// BestOf means the terms are unknown, even on portals with atomic acceptance.
type Seek struct {
	Player  int64  `json:"player"`
	Name    string `json:"name"`
	Mode    string `json:"mode"`
	Server  string `json:"server"`
	Room    string `json:"room"`
	Renewed int64  `json:"renewed"`
	Checked bool   `json:"checked,omitempty"` // server supports atomic acceptance of this snapshot
	BestOf  int    `json:"bestOf,omitempty"`
}

// Keep an omitted format distinct from an explicit invalid value. Neither
// null nor zero is an invitation for the client to substitute its own terms.
func (s *Seek) UnmarshalJSON(data []byte) error {
	type plain Seek
	var row struct {
		plain
		BestOf json.RawMessage `json:"bestOf"`
	}
	if err := json.Unmarshal(data, &row); err != nil {
		return err
	}
	switch string(row.BestOf) {
	case "":
	case "1":
		row.plain.BestOf = 1
	case "3":
		row.plain.BestOf = 3
	default:
		return errors.New("ungültiges Format der Gegnersuche")
	}
	*s = Seek(row.plain)
	return nil
}

// Host is a PC host currently waiting for a game.
type Host struct {
	ID      string    `json:"id"`
	Android string    `json:"android"`
	Server  string    `json:"server"`
	Room    string    `json:"room"`
	Game    string    `json:"game"`
	Until   time.Time `json:"until"`
}

// MatchRequest is the JSON body for creating an invited match.
type MatchRequest struct {
	Opponent string `json:"opponent"`
	Mode     string `json:"mode"`
	Server   string `json:"server"`
	Room     string `json:"room"`
}

// SeekRequest is the JSON body for starting or renewing a lobby search.
type SeekRequest struct {
	Mode   string `json:"mode"`
	Server string `json:"server"`
	Room   string `json:"room"`
	BestOf int    `json:"bestOf,omitempty"` // Zero retains the original v1 request.
}

// MatchCreated identifies a match created directly or by accepting a search.
type MatchCreated struct {
	ID string `json:"id"`
}

// HostClaim is returned when a PC host claims a reserved match without the
// Android app. Game is the name visible in the game lobby.
type HostClaim struct {
	ID   string `json:"id"`
	Game string `json:"game"`
	Mode string `json:"mode"`
}

// Home returns the personal client overview for the bearer token's player.
func (c *Client) Home(ctx context.Context, token string) (Home, error) {
	if wait := c.home.remaining(time.Now()); wait > 0 {
		return Home{}, &APIError{Status: http.StatusTooManyRequests, RetryAfter: wait, Retryable: true}
	}
	home := Home{}
	if err := c.call(ctx, http.MethodGet, "/api/client/home", token, nil, &home); err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status == http.StatusTooManyRequests {
			retry := *api
			retry.RetryAfter = c.home.limited(time.Now(), api.RetryAfter)
			return Home{}, &retry
		}
		return Home{}, err
	}
	if err := validateHome(home); err != nil {
		return Home{}, c.protocol(err.Error())
	}
	c.home.success(time.Now())
	return home, nil
}

var homeRequiredFields = [...]string{
	"player", "clientApi", "matches", "opponents", "ownSeek", "seeking", "hosts",
}

var homeMatchRequiredFields = [...]string{
	"id", "game", "mode", "state", "server", "room", "opponent", "host", "winner", "seconds",
	"pcWinner", "pcSeconds", "expires", "role", "appPaired", "hostState", "hostUntil", "actions",
}

func validateHome(home Home) error {
	if !hasJSONFields(home.present, homeRequiredFields[:]) {
		return errors.New("der persönlichen Übersicht fehlt ein Pflichtfeld")
	}
	if home.ClientAPI != ClientAPIVersion {
		return errors.New("die Client-API-Version wird nicht unterstützt")
	}
	if home.Player == "" || home.Matches == nil || home.Opponents == nil || home.Seeking == nil || home.Hosts == nil {
		return errors.New("die persönliche Übersicht hat eine unbekannte Form")
	}
	for _, opponent := range home.Opponents {
		if opponent == "" {
			return errors.New("die Gegnerliste enthält einen ungültigen Namen")
		}
	}
	for _, match := range home.Matches {
		if err := validateHomeMatch(match); err != nil {
			return err
		}
	}
	for _, seek := range home.Seeking {
		if err := validateSeek(seek, true); err != nil {
			return fmt.Errorf("eine öffentliche Suche ist ungültig: %w", err)
		}
	}
	if !home.ValidOwnSeek() {
		return errors.New("die eigene Suche ist ungültig oder widerspricht der öffentlichen Übersicht")
	}
	for _, host := range home.Hosts {
		if !idPattern.MatchString(host.ID) || host.Android == "" || host.Server == "" || host.Room == "" ||
			host.Game == "" || host.Until.IsZero() {
			return errors.New("ein wartender Gastgeber hat eine unbekannte Form")
		}
	}
	return nil
}

func validateHomeMatch(match Match) error {
	if !hasJSONFields(match.present, homeMatchRequiredFields[:]) || match.appPairedNull {
		return errors.New("einer Begegnung der persönlichen Übersicht fehlt ein gültiges Pflichtfeld")
	}
	if !idPattern.MatchString(match.ID) || match.Game == "" || match.Mode == "" || match.State == "" ||
		match.Server == "" || match.Room == "" || match.Opponent == "" || match.Host == "" ||
		(match.Role != RoleGuest && match.Role != RoleHost) || match.Expires.IsZero() || match.Actions == nil {
		return errors.New("eine Begegnung der persönlichen Übersicht hat eine unbekannte Form")
	}
	seen := make(map[string]struct{}, len(match.Actions))
	for _, action := range match.Actions {
		switch action {
		case "claim-host", "observe", "host-presence", DecisionConfirm, DecisionDispute, DecisionCancel:
		default:
			return errors.New("eine Begegnung enthält eine unbekannte oder leere Aktion")
		}
		if _, duplicate := seen[action]; duplicate {
			return errors.New("eine Begegnung enthält eine doppelte Aktion")
		}
		seen[action] = struct{}{}
	}
	if match.HostState != nil {
		switch *match.HostState {
		case PresenceWaiting, PresencePlaying, PresenceClosed:
		default:
			return errors.New("eine Begegnung enthält einen unbekannten Hoststatus")
		}
	}
	if match.HostUntil != nil && match.HostUntil.IsZero() {
		return errors.New("eine Begegnung enthält eine ungültige Hostzeit")
	}
	return nil
}

func hasJSONFields(present map[string]struct{}, required []string) bool {
	for _, name := range required {
		if _, ok := present[name]; !ok {
			return false
		}
	}
	return true
}

// ValidOwnSeek checks the authenticated search against its optional public
// counterpart. Older portals omit the player's public row or the format.
// Checked describes acceptance support and need not appear in ownSeek.
func (h Home) ValidOwnSeek() bool {
	if !h.validSeekRevision() {
		return false
	}
	own := h.OwnSeek
	var player int64
	if own != nil {
		if h.Player == "" || validateSeek(*own, false) != nil || own.Player < 0 ||
			own.Name != "" && !strings.EqualFold(own.Name, h.Player) {
			return false
		}
		player = own.Player
	}
	found := false
	for _, s := range h.Seeking {
		if !strings.EqualFold(s.Name, h.Player) {
			continue
		}
		if own == nil || found || validateSeek(s, true) != nil || player != 0 && player != s.Player ||
			s.Mode != own.Mode || s.Server != own.Server || s.Room != own.Room || s.Renewed != own.Renewed ||
			s.BestOf != 0 && own.BestOf != 0 && s.BestOf != own.BestOf {
			return false
		}
		player, found = s.Player, true
	}
	// A hostile or stale response may assign the same player number to a
	// second name, including in an earlier row.
	if player != 0 {
		for _, s := range h.Seeking {
			if s.Player == player && !strings.EqualFold(s.Name, h.Player) {
				return false
			}
		}
	}
	return true
}

func validSeekFormat(bestOf int) bool {
	return bestOf == 0 || bestOf == 1 || bestOf == 3
}

func validateSeek(seek Seek, public bool) error {
	if seek.Mode == "" || seek.Server == "" || seek.Room == "" || seek.Renewed <= 0 ||
		!validSeekFormat(seek.BestOf) ||
		(public && (seek.Player <= 0 || seek.Name == "")) {
		return errors.New("fehlende oder ungültige Felder")
	}
	return nil
}

// CreateMatch invites request.Opponent to a match and returns its ID.
func (c *Client) CreateMatch(ctx context.Context, token string, request MatchRequest) (MatchCreated, error) {
	created := MatchCreated{}
	if err := c.call(ctx, http.MethodPost, "/api/client/matches", token, request, &created); err != nil {
		return MatchCreated{}, err
	}
	if !idPattern.MatchString(created.ID) {
		return MatchCreated{}, c.protocol("die erstellte Begegnung hat keine gültige Kennung")
	}
	return created, nil
}

// ClaimHost claims a reserved match for a PC host without a paired Android app.
func (c *Client) ClaimHost(ctx context.Context, token, matchID string) (HostClaim, error) {
	path, err := clientMatchPath(matchID, "claim-host")
	if err != nil {
		return HostClaim{}, err
	}
	claim := HostClaim{}
	if err := c.call(ctx, http.MethodPost, path, token, struct{}{}, &claim); err != nil {
		return HostClaim{}, err
	}
	if claim.ID != matchID || !idPattern.MatchString(claim.ID) || claim.Game == "" || claim.Mode == "" {
		return HostClaim{}, c.protocol("die Bestätigung der Host-Übernahme hat eine unbekannte Form")
	}
	return claim, nil
}

// Presence writes the PC host's waiting, playing or closed state.
func (c *Client) Presence(ctx context.Context, token, matchID, state string) (Receipt, error) {
	switch state {
	case PresenceWaiting, PresencePlaying, PresenceClosed:
	default:
		return Receipt{}, errors.New("Der Hoststatus ist ungültig.")
	}
	path, err := clientMatchPath(matchID, "presence")
	if err != nil {
		return Receipt{}, err
	}
	receipt := Receipt{}
	payload := struct {
		State string `json:"state"`
	}{State: state}
	if err := c.call(ctx, http.MethodPost, path, token, payload, &receipt); err != nil {
		return Receipt{}, err
	}
	if receipt.Status != state {
		return Receipt{}, c.protocol("die Quittung des Hoststatus hat eine unbekannte Form")
	}
	return receipt, nil
}

// Decision confirms, disputes or cancels a match as its guest.
func (c *Client) Decision(ctx context.Context, token, matchID, action string) (Receipt, error) {
	return c.sendDecision(ctx, token, matchID, action, "")
}

// DecisionChecked sends one decision conditional on the portal's current
// match reference. A server without this operation will reject "checked".
// A failed check or an uncertain receipt never triggers a legacy POST.
func (c *Client) DecisionChecked(ctx context.Context, token, matchID, action, ref string) (Receipt, error) {
	if token == "" || strings.ContainsAny(token, " \r\n\t") || !gameRef.MatchString(ref) {
		return Receipt{}, c.protocol("ungültige Angaben zur Gastentscheidung")
	}
	return c.sendDecision(ctx, token, matchID, action, ref)
}

func (c *Client) sendDecision(ctx context.Context, token, matchID, action, ref string) (Receipt, error) {
	status := map[string]string{
		DecisionConfirm: "confirmed",
		DecisionDispute: "disputed",
		DecisionCancel:  "cancelled",
	}[action]
	if status == "" {
		return Receipt{}, errors.New("Die Entscheidung ist ungültig.")
	}
	path, err := clientMatchPath(matchID, "decision")
	if err != nil {
		return Receipt{}, err
	}
	receipt := Receipt{}
	payload := struct {
		Action   string `json:"action"`
		Decision string `json:"decision,omitempty"`
		Ref      string `json:"ref,omitempty"`
	}{Action: action}
	if ref != "" {
		payload.Action, payload.Decision, payload.Ref = "checked", action, ref
	}
	if err := c.call(ctx, http.MethodPost, path, token, payload, &receipt); err != nil {
		if ref != "" {
			// A server error can echo the request. Keep the status and
			// retry metadata but never return its text to the caller.
			var api *APIError
			if errors.As(err, &api) {
				return Receipt{}, &APIError{Status: api.Status, Retryable: api.Retryable, RetryAfter: api.RetryAfter}
			}
			if errors.Is(err, ErrNetwork) {
				return Receipt{}, ErrNetwork
			}
		}
		return Receipt{}, err
	}
	if receipt.Status != status {
		return Receipt{}, c.protocol("die Quittung der Entscheidung hat eine unbekannte Form")
	}
	return receipt, nil
}

// Seek submits one search. The status receipt does not prove the format:
// an older portal may ignore bestOf. Never resend or stop on that basis.
func (c *Client) Seek(ctx context.Context, token string, request SeekRequest) (Receipt, error) {
	if !validSeekFormat(request.BestOf) {
		return Receipt{}, c.protocol("ungültiges Format der Gegnersuche")
	}
	if request.BestOf != 0 && (token == "" || strings.ContainsAny(token, " \r\n\t") || !request.validTerms()) {
		return Receipt{}, c.protocol("ungültige Angaben zur Gegnersuche")
	}
	receipt := Receipt{}
	if err := c.call(ctx, http.MethodPost, "/api/client/seek", token, request, &receipt); err != nil {
		return Receipt{}, err
	}
	if receipt.Status != "seeking" {
		return Receipt{}, c.protocol("die Quittung der Suche hat eine unbekannte Form")
	}
	return receipt, nil
}

// StopSeek stops the player's lobby search. Stopping an absent search is also
// acknowledged with status stopped by the portal.
func (c *Client) StopSeek(ctx context.Context, token string) (Receipt, error) {
	receipt := Receipt{}
	if err := c.call(ctx, http.MethodPost, "/api/client/seek/stop", token, struct{}{}, &receipt); err != nil {
		return Receipt{}, err
	}
	if receipt.Status != "stopped" {
		return Receipt{}, c.protocol("die Quittung des Suchstopps hat eine unbekannte Form")
	}
	return receipt, nil
}

// ErrSeekChanged is safe to display, even when the server returned a private error.
var ErrSeekChanged = errors.New("Die Suche ist nicht mehr verfügbar oder kann so nicht angenommen werden. Aktualisiere die Begegnungen und prüfe die Angaben.")

// AcceptSeekSelection never retries a write. An older server might ignore new fields,
// so it gets an additional Home check and its original empty POST only with consent.
func (c *Client) AcceptSeekSelection(ctx context.Context, token, host string, seek Seek, allowLegacy bool) (MatchCreated, error) {
	if host == "" || validateSeek(seek, true) != nil || (seek.Checked && seek.BestOf == 0) || (!seek.Checked && !allowLegacy) {
		return MatchCreated{}, ErrSeekChanged
	}
	if !seek.Checked {
		fresh, err := c.Home(ctx, token)
		if err != nil {
			return MatchCreated{}, err
		}
		if fresh.Player == host {
			for _, current := range fresh.Seeking {
				if current == seek {
					return c.AcceptSeek(ctx, token, seek.Name)
				}
			}
		}
		return MatchCreated{}, ErrSeekChanged
	}
	return c.acceptSeek(ctx, token, "/api/client/seek/accept-checked", struct {
		Host string `json:"host"`
		Seek
	}{host, seek})
}

// AcceptSeek retains the original client v1 wire format.
func (c *Client) AcceptSeek(ctx context.Context, token, name string) (MatchCreated, error) {
	if name == "" {
		return MatchCreated{}, errors.New("Der Spielername ist ungültig.")
	}
	path := "/api/client/seek/" + url.PathEscape(name) + "/accept"
	return c.acceptSeek(ctx, token, path, struct{}{})
}

func (c *Client) acceptSeek(ctx context.Context, token, path string, body any) (MatchCreated, error) {
	created := MatchCreated{}
	if err := c.call(ctx, http.MethodPost, path, token, body, &created); err != nil {
		return MatchCreated{}, err
	}
	if !idPattern.MatchString(created.ID) {
		return MatchCreated{}, c.protocol("die angenommene Suche ergab keine gültige Begegnungskennung")
	}
	return created, nil
}

func clientMatchPath(matchID, action string) (string, error) {
	if !idPattern.MatchString(matchID) {
		return "", errors.New("Die Begegnungskennung ist ungültig.")
	}
	return "/api/client/matches/" + url.PathEscape(matchID) + "/" + action, nil
}
