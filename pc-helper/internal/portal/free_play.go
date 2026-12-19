package portal

import (
	"context"
	"net/http"
	"regexp"
	"time"
)

// ReadyPreferences are labels for meeting other players. They never select
// a local file, start a game or change a ranked match.
type ReadyPreferences struct {
	Name    string   `json:"name"`
	Schemes []string `json:"schemes"`
	Server  string   `json:"server"`
}

type ReadyPlayer struct {
	Name    string   `json:"name"`
	Schemes []string `json:"schemes"`
	Server  string   `json:"server"`
	Room    string   `json:"room"`
	Source  string   `json:"source"`
	Until   string   `json:"until"`
}

func (p ReadyPlayer) valid() bool {
	_, err := time.Parse(time.RFC3339Nano, p.Until)
	if err != nil || len(p.Name) == 0 || len(p.Name) > 80 || len(p.Room) == 0 || len(p.Room) > 80 ||
		(p.Server != "FRAG_NET" && p.Server != "NETWORKS_333") ||
		(p.Source != "portal" && p.Source != "client" && p.Source != "lobby") ||
		p.Schemes == nil || len(p.Schemes) > 12 {
		return false
	}
	for _, label := range p.Schemes {
		if len(label) == 0 || len(label) > 192 {
			return false
		}
	}
	return true
}

const freePath = "/api/free-play"

var readyKey = regexp.MustCompile(`^[a-zA-Z0-9_-]{43}$`)

func (c *Client) ReadyPlayers(ctx context.Context) ([]ReadyPlayer, error) {
	var reply struct {
		Players []ReadyPlayer `json:"players"`
	}
	if err := c.call(ctx, http.MethodGet, freePath, "", nil, &reply); err != nil {
		return nil, err
	}
	if reply.Players == nil || len(reply.Players) > 256 {
		return nil, ErrProtocol
	}
	for _, p := range reply.Players {
		if !p.valid() {
			return nil, ErrProtocol
		}
	}
	return reply.Players, nil
}

func (c *Client) SetReady(ctx context.Context, key string, prefs ReadyPreferences) (string, ReadyPlayer, error) {
	var reply struct {
		Token  string      `json:"token"`
		Player ReadyPlayer `json:"player"`
	}
	if prefs.Schemes == nil {
		prefs.Schemes = []string{}
	}
	if err := c.call(ctx, http.MethodPost, freePath, key, prefs, &reply); err != nil {
		return "", ReadyPlayer{}, err
	}
	if !readyKey.MatchString(reply.Token) || !reply.Player.valid() || reply.Player.Source != "client" {
		return "", ReadyPlayer{}, ErrProtocol
	}
	return reply.Token, reply.Player, nil
}

func (c *Client) StopReady(ctx context.Context, key string) error {
	if !readyKey.MatchString(key) {
		return ErrProtocol
	}
	var reply struct {
		Status string `json:"status"`
	}
	if err := c.call(ctx, http.MethodPost, freePath+"/stop", key, struct{}{}, &reply); err != nil {
		return err
	}
	if reply.Status != "stopped" {
		return ErrProtocol
	}
	return nil
}
