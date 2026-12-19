package netmenu

import (
	"context"
	"errors"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/clientapp"
	"bngpilot/pc-helper/internal/lobby"
	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/pregame"
)

var (
	errParticipants   = errors.New("Die beiden Spieler sind im Raum nicht mehr eindeutig zugeordnet. Prüft die Teilnehmer und öffnet die Begegnung erneut.")
	errAmbiguousPair  = errors.New("Mehrere gekoppelte Begegnungen passen zu diesem Angebot. Prüft eure Begegnungen und klärt die offene Zuordnung vor dem Start.")
	errAmbiguousOffer = errors.New("Mehrere Angebote passen. Klärt mit dem Gastgeber, welches offen bleiben soll.")
)

// The two lobby IDs belong to this connection and room. They are neither
// DirectPlay IDs nor portal account IDs. Never transfer them to another attempt.
type rankedBinding struct {
	players                   [2]rankedPlayer
	joined, released, handoff bool
	launch                    launchCard
}

// Only the last Home check after TakeRound can bind a card to a result.
// Keep identity fields by value, without reports, actions or session data.
type launchCard struct {
	id, game, mode, server, room string
	host, guest, role            string
	appPaired, tournament        bool
}

func cardIdentity(p clientapp.MatchView) launchCard {
	return launchCard{
		id: p.ID, game: p.Game, mode: p.Mode, server: p.Server, room: p.Room,
		host: p.Host, guest: p.Opponent, role: p.Role, appPaired: p.AppPaired, tournament: p.Tournament,
	}
}

type rankedPlayer struct {
	id   int
	name string
}

// A bare alias says which person hosts, but not which of their paired
// matches is being played. An explicit Android game title can disambiguate
// matches, unless the title itself is another ambiguous alias or reused.
func rankedOffer(matches []clientapp.MatchView, p clientapp.MatchView, title string) error {
	alias := strings.EqualFold(title, p.Host)
	if title == "" || (!alias && !strings.EqualFold(title, p.Game)) {
		return errPair
	}
	for _, other := range matches {
		if other.ID == p.ID || other.State != portal.StatePaired || other.Server != p.Server ||
			!strings.EqualFold(other.Room, p.Room) || !strings.EqualFold(other.Host, p.Host) ||
			!strings.EqualFold(other.Opponent, p.Opponent) {
			continue
		}
		// After a game the portal keeps the match paired for reports, but
		// closed is final for hosting. Never infer closure from an expired
		// waiting lease. An explicitly reused game title remains ambiguous.
		if alias && other.HostState == portal.PresenceClosed && !strings.EqualFold(other.Game, title) {
			continue
		}
		// Even different modes and tournaments can share an advertised alias.
		if alias || strings.EqualFold(other.Game, title) {
			return errAmbiguousPair
		}
	}
	return nil
}

// A host may open a match before the invited guest enters the room. If
// already visible, remember their identity even before DirectPlay connects.
func (a *attempt) bindPlayers(v lobby.Snapshot, waiting bool) error {
	if !v.Connected || v.Connection == 0 || v.RoomID <= 0 || v.Nickname != a.nickname ||
		v.RoomName != a.room || v.Server != a.match.Server {
		return lobby.ErrStale
	}
	var pair [2]rankedPlayer
	for i, name := range []string{a.match.Host, a.match.Opponent} {
		for _, p := range v.Players {
			if strings.EqualFold(p.Name, name) {
				if p.ID <= 0 || pair[i].id != 0 {
					return errParticipants
				}
				pair[i] = rankedPlayer{p.ID, p.Name}
			}
		}
		prior := a.ranked.players[i]
		if pair[i].id == 0 && waiting && a.hosting && i == 1 && prior.id == 0 {
			continue
		}
		if pair[i].id == 0 || prior.id != 0 && prior != pair[i] {
			return errParticipants
		}
	}
	if pair[0].id == pair[1].id {
		return errParticipants
	}
	// A differently named bystander cannot share a participant's ID.
	for _, p := range v.Players {
		if p.ID == pair[0].id && p.Name != pair[0].name ||
			pair[1].id != 0 && p.ID == pair[1].id && p.Name != pair[1].name {
			return errParticipants
		}
	}
	a.ranked.players = pair
	return nil
}

// The game ID and player ID come from different lobby tables. Even an
// Android game title must bind to the portal host, never to a player
// whose alias happens to equal the title. Older callers omit PeerID.
func (a *attempt) selectRankedGuest(q Command, v lobby.Snapshot) error {
	if q.PeerID != 0 && q.PeerID != a.ranked.players[0].id {
		return errParticipants
	}
	if q.Protected != (q.Password != "") {
		return lobby.ErrStale
	}
	a.offer = lobby.GameOffer{Server: v.Server, Connection: q.Connection, RoomID: q.RoomID,
		GameID: q.GameID, Name: q.Title, Protected: q.Protected}
	return a.checkListedOffer(v, false)
}

type guestLobby interface {
	Snapshot() lobby.Snapshot
	ResolveGame(context.Context, int) (lobby.GameOffer, error)
}

// Resolve exactly once. For a portal guest the lobby may have changed
// during Home or installation checks; reject a stale row before any lookup.
func (a *attempt) resolveGuest(ctx context.Context, c guestLobby, q Command, v lobby.Snapshot) error {
	if a.match.ID != "" {
		if err := a.rankedRoom(c.Snapshot()); err != nil {
			return err
		}
	}
	o, err := c.ResolveGame(ctx, q.GameID)
	if err != nil {
		return err
	}
	if err := validateOffer(q, o, v, a.match); err != nil {
		return err
	}
	a.offer = o
	if a.match.ID != "" {
		return a.rankedRoom(c.Snapshot())
	}
	return nil
}

// A later table must still contain the same offer, not a replacement.
func (a *attempt) rankedRoom(v lobby.Snapshot) error {
	if err := a.checkListedOffer(v, false); err != nil {
		return err
	}
	return a.bindPlayers(v, false)
}

func (a *attempt) checkListedOffer(v lobby.Snapshot, acceptHostAlias bool) error {
	if !sameRoom(a.offer, v) || a.offer.GameID <= 0 || (v.Published != nil) != a.hosting ||
		a.hosting && *v.Published != a.offer {
		return lobby.ErrStale
	}
	found, ambiguous := false, false
	for _, game := range v.Games {
		if game.ID == a.offer.GameID {
			// A server can echo a group's marked title or display the hosting
			// alias. A guest must still see the exact row it originally joined.
			expectedName := game.Name == a.offer.Name ||
				acceptHostAlias && a.hosting && game.Name == a.offer.RelayName
			if found || !expectedName || game.Protected != a.offer.Protected {
				return lobby.ErrStale
			}
			found = true
		} else if !a.hosting && a.match.ID != "" && game.Name != "" &&
			(strings.EqualFold(game.Name, a.match.Host) || strings.EqualFold(game.Name, a.match.Game)) {
			// Another matching row can appear after the guest selected the
			// only candidate, even while resolving its relay owner.
			ambiguous = true
		}
	}
	if !found {
		return lobby.ErrStale
	}
	if ambiguous {
		return errAmbiguousOffer
	}
	return nil
}

func (a *attempt) checkRanked(home clientapp.Snapshot, v lobby.Snapshot, s pregame.Snapshot, now time.Time) error {
	a.ranked.launch = launchCard{}
	p, err := paired(home, v, a.match.ID, a.hosting, now)
	if err != nil {
		return err
	}
	if !sameRoom(a.offer, v) || a.nickname != v.Nickname || a.room != v.RoomName || p.Game != a.match.Game ||
		p.Mode != a.match.Mode || p.Host != a.match.Host || p.Opponent != a.match.Opponent ||
		p.AppPaired != a.match.AppPaired || p.Tournament != a.match.Tournament || s.Trio || s.MultiTeam ||
		s.Hosting != a.hosting || !strings.EqualFold(p.Host, s.Host) || !strings.EqualFold(p.Opponent, s.Guest) ||
		!strings.EqualFold(p.Host, a.offer.RelayName) {
		return errPair
	}
	if err := rankedOffer(home.Matches, p, a.offer.Name); err != nil {
		return err
	}
	// After release the PC host normally withdraws the offer, disconnecting
	// its lobby socket and acquiring a new ID before the delayed guest launch.
	if !a.ranked.handoff {
		if err := a.rankedRoom(v); err != nil {
			return err
		}
		a.ranked.joined = true
	} else if a.ranked.joined && a.ranked.released {
		a.ranked.launch = cardIdentity(p)
	}
	return nil
}

// In a two-player setup the only outgoing message after local preparation
// is terrain-ready (guest) or launch (host). This hook runs synchronously in
// the menu actor, before the peer can act on that final message. New() may
// also send the initial hello before the attempt's session is populated.
func (a *attempt) rankedSender(preflight func() error, send func(uint32, []byte) error) func(uint32, []byte) error {
	return func(to uint32, data []byte) error {
		if a.session == nil || !a.session.WaitingForLaunch() {
			return send(to, data)
		}
		if !a.ranked.joined || a.ranked.released {
			return errPair
		}
		if err := preflight(); err != nil {
			return err
		}
		if err := send(to, data); err != nil {
			return err
		}
		a.ranked.released = true
		return nil
	}
}
