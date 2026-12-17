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
)

// TitleSetup is the confirmation shown only after the opponent's account
// has been verified by number in the authenticated profile API.
type TitleSetup struct {
	Mode      string `json:"mode"`
	Opponent  string `json:"opponent"`
	Qualifier bool   `json:"qualifier"`
	Selected  int64  `json:"selected"`
	Ref       string `json:"ref"`
}

// TitleRound is internal evidence for the controller's separate Home check.
type TitleRound struct {
	Series   SeriesView `json:"-"`
	Opponent string     `json:"-"`
	Role     string     `json:"-"`
}

func (id scheduleIdentity) rivalID() int64 {
	if id.Player == id.A {
		return id.B
	}
	return id.A
}

// The assignment and series are stable between rounds. The current round
// is resolved on every open and is never supplied by the desktop window.
func (s *personalSnapshot) titleSeriesRef(token, action, opponent string) string {
	d := s.view.Title.Appointment
	mac := hmac.New(sha256.New, []byte(token))
	if err := json.NewEncoder(mac).Encode([]any{"bngpilot/league-title-series/v1", action, s.schedule,
		s.series, d.Selected, d.OfferedBy, d.Slots, opponent}); err != nil {
		return ""
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func (c *Client) titleSeriesSource(ctx context.Context, token, account, mode, action, ref string) (*personalSnapshot, string, error) {
	if !ValidTitleRef(ref) {
		return nil, "", c.protocol("ungültige Auswahl der Titelserie")
	}
	s, err := c.readPersonal(ctx, token, account, mode)
	if err != nil {
		return nil, "", err
	}
	id, d := s.schedule, s.view.Title.Appointment
	if id == nil || d == nil ||
		action == "open" && !hmac.Equal([]byte(d.OpenRef), []byte(ref)) ||
		action == "prepare" && !hmac.Equal([]byte(d.PrepareRef), []byte(ref)) ||
		action == "create" && d.PrepareRef == "" {
		return nil, "", ErrLeagueTitleChanged
	}
	// profiles.comparison always selects the authenticated visitor when
	// neither a rival nor a preview is requested. Check both identities.
	var profile struct {
		profileIdentity
		Champion   *bool
		Comparison struct{ Rival int64 }
	}
	rival := id.rivalID()
	query := url.Values{"mode": {mode}, "id": {strconv.FormatInt(rival, 10)}}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/profile", query, token, nil, &profile); err != nil {
		return nil, "", err
	}
	name := profile.Player.Name
	if profile.Mode != mode || profile.Player.ID != rival || !profileName(name) || strings.EqualFold(name, account) ||
		profile.Private != nil || profile.Comparison.Rival != id.Player ||
		profile.Champion == nil || *profile.Champion != (id.Holder == rival) ||
		action == "create" && !hmac.Equal([]byte(s.titleSeriesRef(token, action, name)), []byte(ref)) {
		return nil, "", ErrLeagueTitleChanged
	}
	return s, name, nil
}

func (c *Client) PrepareTitleSeries(ctx context.Context, token, account, mode, ref string) (*TitleSetup, error) {
	s, name, err := c.titleSeriesSource(ctx, token, account, mode, "prepare", ref)
	if err != nil {
		return nil, err
	}
	choice := s.titleSeriesRef(token, "create", name)
	if !ValidTitleRef(choice) {
		return nil, ErrLeagueTitleChanged
	}
	return &TitleSetup{Mode: mode, Opponent: name, Qualifier: s.schedule.Qualifier,
		Selected: s.view.Title.Appointment.Selected, Ref: choice}, nil
}

func (c *Client) TitleSeries(ctx context.Context, token, account, mode, action, ref, server, room string) (*TitleRound, error) {
	switch action {
	case "open":
		if server != "" || room != "" {
			return nil, c.protocol("eine bestehende Titelserie hat bereits einen Raum")
		}
	case "create":
		if serverTexts[server] == "" || !linkedRoom.MatchString(room) || strings.TrimSpace(room) != room {
			return nil, c.protocol("ungültiger Server oder Raum für die Titelserie")
		}
	default:
		return nil, c.protocol("unbekannte Aktion zur Titelserie")
	}
	s, name, err := c.titleSeriesSource(ctx, token, account, mode, action, ref)
	if err != nil {
		return nil, err
	}
	if action == "open" {
		return c.readTitleRound(ctx, token, s, name, false)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// core.challenge maps kind=title to a qualifier when appropriate.
	// reserveMatch(me, other, ...) always makes the requester the guest.
	id := s.schedule
	body := map[string]string{
		"mode": mode, "action": "play", "kind": "title", "id": id.Duel,
		"opponent": strconv.FormatInt(id.rivalID(), 10), "bestOf": "3", "server": server, "room": room,
	}
	var reply struct{ Location string }
	if err := c.callQuery(ctx, http.MethodPost, "/api/client/league/match", nil, token, body, &reply); err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status >= 400 && api.Status < 500 {
			return nil, err
		}
		return nil, errors.Join(ErrLeagueTitleUnconfirmed, err)
	}
	created, ok := strings.CutPrefix(reply.Location, "/matches/")
	if !ok || !idPattern.MatchString(created) || created == id.Duel || created == id.Race {
		return nil, ErrLeagueTitleUnconfirmed
	}
	after, err := c.readPersonal(ctx, token, account, mode)
	if err != nil {
		return nil, errors.Join(ErrLeagueTitleUnconfirmed, err)
	}
	previous, current := s.view.Title.Appointment, after.view.Title.Appointment
	if after.schedule == nil || *after.schedule != *id || after.series != created ||
		current == nil || current.OpenRef == "" || current.Selected != previous.Selected ||
		current.OfferedBy != previous.OfferedBy || !slices.Equal(current.Slots, previous.Slots) {
		return nil, ErrLeagueTitleUnconfirmed
	}
	round, err := c.readTitleRound(ctx, token, after, name, true)
	if err != nil {
		return nil, errors.Join(ErrLeagueTitleUnconfirmed, err)
	}
	return round, nil
}

// /league/match includes gameInfo for the signed-in player's unfinished
// series. Scan the entire list, even after a match, to catch alias conflicts.
func (c *Client) readTitleRound(ctx context.Context, token string, s *personalSnapshot, name string, created bool) (*TitleRound, error) {
	id := s.schedule
	var list struct {
		Mode        string
		Invitations []struct {
			roundSeriesEntry
			Title, Formal       *bool
			Tournament, Started json.RawMessage
			InvitationExpired   bool
		}
	}
	query := url.Values{"mode": {id.Mode}}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/league/match", query, token, nil, &list); err != nil {
		return nil, err
	}
	if list.Mode != id.Mode || list.Invitations == nil {
		return nil, c.protocol("unvollständige Übersicht der Titelserie")
	}
	kind := "title"
	if id.Qualifier {
		kind = "qualifier"
	}
	var result *TitleRound
	seen := map[string]bool{id.Race: true, id.Duel: true}
	for _, row := range list.Invitations {
		v := row.view()
		if !row.uniqueOpen(id.Mode, seen) || v == nil || row.PC != id.Player && row.Android != id.Player {
			return nil, c.protocol("die eigene Serienübersicht ist nicht eindeutig")
		}
		if row.ID != s.series {
			if row.Match == s.series || row.Kind == "title" || row.Kind == "qualifier" || row.Title != nil && *row.Title {
				return nil, ErrLeagueTitleChanged
			}
			continue
		}
		if row.State != "open" || v.Paused || !v.Rated || v.BestOf != 3 || row.Kind != kind ||
			row.Title == nil || *row.Title != !id.Qualifier || row.Formal == nil || *row.Formal ||
			string(row.Tournament) != "null" || row.InvitationExpired ||
			created && (row.Match != row.ID || len(row.Rounds) != 0 || row.PC != id.Player) {
			return nil, ErrLeagueTitleChanged
		}
		if row.Match != row.ID {
			// nextRound also handles an interrupted first round with no
			// score. In either case the series started and was unpaused.
			started, valid := personalNumber(row.Started)
			if !valid || started == 0 || started > 8640000000000000 || string(row.Paused) != "false" {
				return nil, ErrLeagueTitleChanged
			}
		}
		role := RoleGuest
		if row.Android == id.Player && row.PC == id.rivalID() {
			role = RoleHost
		} else if row.PC != id.Player || row.Android != id.rivalID() {
			return nil, ErrLeagueTitleChanged
		}
		result = &TitleRound{Series: *v, Opponent: name, Role: role}
	}
	if result == nil {
		return nil, ErrLeagueTitleChanged
	}
	return result, nil
}
