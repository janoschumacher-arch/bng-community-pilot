package lobby

import (
	"context"
	"errors"
	"strings"
	"time"
)

func (s *session) table(ctx context.Context, kind int) ([]Entry, error) {
	var request []byte
	switch kind {
	case listRooms:
		request = words(kind, v4, 0)
	case listUsers, listGames:
		request = words(kind, v2|v4, s.state.RoomID, 0)
	default:
		return nil, errProtocol
	}
	var entries []Entry
	seen := make(map[int]bool)
	invalid := false
	err := s.exchange(ctx, request, func(p packet) bool {
		switch p.code {
		case listEnd:
			return true
		case listItem:
			if p.value1 > 0 && validName(p.name) {
				if seen[p.value1] {
					invalid = true
					return true
				}
				seen[p.value1] = true
				entry := Entry{ID: p.value1, Name: p.name, Nation: p.nation, Protected: p.access == 2}
				if kind == listRooms {
					// Only 1 explicitly permits entry. Keep unknown or absent
					// access in the list as locked so a same-name alternative
					// cannot silently become the only candidate on reconnect.
					entry.UnknownAccess = p.access != 1 && p.access != 2
					entry.Protected = p.access != 1
				}
				entries = append(entries, entry)
			}
		}
		return false
	})
	if invalid {
		return nil, errProtocol
	}
	return entries, err
}

func find(entries []Entry, id int) (Entry, bool) {
	for _, e := range entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// The room search also finds case variants. They can make a saved name
// ambiguous, but only an exact match can ever select a room automatically.
// Inspect the full list, including blocked rooms, independently of UI filters.
func roomByName(rooms []Entry, name string) (Entry, refusal) {
	var found Entry
	for _, r := range rooms {
		if !strings.EqualFold(r.Name, name) {
			continue
		}
		if found.ID != 0 {
			return Entry{}, "Mehrere Räume haben diesen Namen. Wähle einen offenen Raum aus der Liste."
		}
		found = r
	}
	switch {
	case found.ID == 0:
		return Entry{}, ""
	case found.Name != name:
		return Entry{}, "Ein Raum mit anderer Groß- und Kleinschreibung ist bereits vorhanden. Prüfe die Raumliste."
	case found.UnknownAccess:
		return Entry{}, "Der Zugang zum gewünschten Raum ist unbekannt. Wähle einen offenen Raum."
	case found.Protected:
		return Entry{}, "Der gewünschte Raum ist geschützt. Wähle einen offenen Raum."
	default:
		return found, ""
	}
}

func (s *session) rooms(ctx context.Context) error {
	// A notification interleaved with these rows invalidates the result
	// for writes. Do not consume a pending player/game refresh here.
	s.roomDirty = false
	rooms, err := s.table(ctx, listRooms)
	if err != nil {
		return err
	}
	// Every list can invalidate the current membership, even before the
	// next heartbeat. Do not query or leave a room whose ID was reused.
	if s.state.RoomID != 0 {
		r, ok := find(rooms, s.state.RoomID)
		if !ok || r.Name != s.state.RoomName || r.Protected {
			return errConnection
		}
	}
	s.state.Rooms = rooms
	return nil
}

// A user action may beat the next idle tick after a structural notification.
// Check once, before the first write, never between publication and its ACKs.
func (s *session) confirmRooms(ctx context.Context) error {
	if !s.roomDirty {
		return nil
	}
	if err := s.rooms(ctx); err != nil {
		return err
	}
	if s.roomDirty {
		return ErrStale
	}
	return nil
}

func (s *session) contents(ctx context.Context) error {
	if s.state.RoomID != 0 {
		players, err := s.table(ctx, listUsers)
		if err != nil {
			return err
		}
		games, err := s.table(ctx, listGames)
		if err != nil {
			return err
		}
		s.state.Players = players
		s.state.Games = games
	}
	s.refreshed = time.Now()
	s.checkedAt = s.client.times.wallNow()
	s.noteLists()
	return nil
}

// The monotonic clock can stop during suspension. Keep wall time as a second
// signal, so a backwards clock adjustment cannot suppress ordinary heartbeats.
func (s *session) overdue() bool {
	return !s.refreshed.IsZero() && (time.Since(s.refreshed) >= s.client.times.keepAlive ||
		s.client.times.wallNow().Sub(s.checkedAt) >= s.client.times.keepAlive)
}

func (s *session) refresh(ctx context.Context) error {
	s.dirty = false
	if err := s.rooms(ctx); err != nil {
		return err
	}
	return s.contents(ctx)
}

func (s *session) openRoom(ctx context.Context, id int, rooms []Entry, name string) error {
	if id != 0 && id == s.state.RoomID {
		if err := s.reserveRoomAction(); err != nil {
			return err
		}
		return s.refresh(ctx)
	}
	lookup := func(list []Entry) (Entry, bool) {
		if name == "" {
			return find(list, id)
		}
		r, problem := roomByName(list, name)
		return r, problem == "" && r.ID == id
	}
	selected, ok := lookup(rooms)
	if !ok {
		return ErrStale
	}
	if selected.UnknownAccess {
		return refusal("Der Zugang zu diesem Raum ist unbekannt. Ein Beitritt ist nicht möglich.")
	}
	if selected.Protected {
		return refusal("Dieser Raum ist geschützt.")
	}
	if s.state.Published != nil {
		return refusal("Ziehe zuerst deine Partie zurück.")
	}
	// A switch includes its leave, join and list checks. Restoring a
	// connection calls join directly and is not another user action.
	if err := s.reserveRoomAction(); err != nil {
		return err
	}
	if err := s.rooms(ctx); err != nil {
		return err
	}
	current, ok := lookup(s.state.Rooms)
	if s.roomDirty || !ok || current != selected {
		return ErrStale
	}
	switching := s.state.RoomID != 0
	if err := s.leave(ctx); err != nil {
		return err
	}
	// The target might have changed while awaiting the leave reply.
	// A namesake can appear without invalidating the selected numeric ID.
	if switching && name != "" {
		if err := s.rooms(ctx); err != nil {
			return err
		}
	} else if err := s.confirmRooms(ctx); err != nil {
		return err
	}
	if target, ok := lookup(s.state.Rooms); s.roomDirty || !ok || target != selected {
		return ErrStale
	}
	return s.joinAndRefresh(ctx, id, current.Name)
}

func (s *session) createRoom(ctx context.Context, name string) error {
	if s.state.RoomID != 0 {
		return refusal("Verlasse zuerst den aktuellen Raum.")
	}
	if !validName(name) {
		return refusal("Benutze einen Raumnamen mit 1–19 westeuropäischen Zeichen.")
	}
	// An overdue list was refreshed by execute. Resolve an intervening
	// notification before writing 700, never between 701 and 800.
	if err := s.confirmRooms(ctx); err != nil {
		return err
	}
	if found, problem := roomByName(s.state.Rooms, name); problem != "" {
		return problem
	} else if found.ID != 0 {
		return refusal("Dieser Raum ist bereits vorhanden. Wähle ihn in der Liste oder verwende einen anderen Namen.")
	}
	if err := s.reserveRoomAction(); err != nil {
		return err
	}
	p, err := s.reply(ctx, createRoom, named(createRoom, name, "", 0, false, s.state.Nation))
	if err != nil {
		return err
	}
	if p.failure == 1 {
		return refusal("Dieser Raumname ist bereits belegt. Aktualisiere die Liste oder verwende einen anderen Namen.")
	}
	if p.failure != 0 || p.value1 <= 0 {
		return refusal("Der Server hat den Raum nicht erstellt.")
	}
	return s.joinAndRefresh(ctx, p.value1, name)
}

func (s *session) join(ctx context.Context, id int, name string) error {
	p, err := s.reply(ctx, joinRoom, roomPacket(joinRoom, id, s.userID))
	if err != nil {
		return err
	}
	if p.failure != 0 {
		return refusal("Der Server hat den Raumbeitritt abgelehnt.")
	}
	s.state.RoomID = id
	s.state.RoomName = name
	s.restore = name
	s.state.Chat = nil
	s.state.ChatReceived = 0
	s.state.Private = nil
	return nil
}

func (s *session) joinAndRefresh(ctx context.Context, id int, name string) error {
	err := s.join(ctx, id, name)
	var rejected refusal
	if err != nil && !errors.As(err, &rejected) {
		return err
	}
	if refreshErr := s.refresh(ctx); refreshErr != nil {
		return refreshErr
	}
	return err
}

func (s *session) leave(ctx context.Context) error {
	if s.state.Published != nil {
		return refusal("Ziehe zuerst deine Partie zurück.")
	}
	if s.state.RoomID == 0 {
		return nil
	}
	if err := s.confirmRooms(ctx); err != nil {
		return err
	}
	p, err := s.reply(ctx, leaveRoom, roomPacket(leaveRoom, s.state.RoomID, s.userID))
	if err != nil {
		return err
	}
	if p.failure != 0 {
		return refusal("Der Server hat den Raumaustritt abgelehnt.")
	}
	s.state.RoomID = 0
	s.state.RoomName = ""
	s.restore = ""
	s.state.Games = nil
	s.state.Players = nil
	s.state.Chat = nil
	s.state.ChatReceived = 0
	s.state.Private = nil
	return nil
}

const needRoom refusal = "Betritt zuerst einen Spielraum."

func (s *session) publishGame(ctx context.Context, name string, protected bool) (GameOffer, error) {
	if s.state.RoomID == 0 {
		return GameOffer{}, needRoom
	}
	if s.state.Published != nil {
		return GameOffer{}, refusal("Du hast bereits eine Partie eröffnet.")
	}
	if !validName(name) {
		return GameOffer{}, refusal("Benutze einen Partienamen mit 1–19 westeuropäischen Zeichen.")
	}
	alias, _ := encode(s.state.Nickname)
	if len(alias) > maxRelayBytes {
		return GameOffer{}, refusal("Zum Hosten darf dein Spielername höchstens 16 Zeichen lang sein.")
	}
	if !takeTrafficSlot(s.traffic().offers[:], s.client.times.now(), 30*time.Second) {
		return GameOffer{}, tooManyOffers
	}
	if err := s.confirmRooms(ctx); err != nil {
		return GameOffer{}, err
	}
	p, err := s.reply(ctx, createGame, named(createGame, name, s.state.Nickname, s.state.RoomID, protected, s.state.Nation))
	if err != nil {
		return GameOffer{}, err
	}
	if p.failure != 0 || p.value1 <= 0 {
		return GameOffer{}, refusal("Der Server hat die Partie nicht angekündigt.")
	}
	id := p.value1
	// The host must join its own offer. A refused second step leaves an
	// orphan announcement on the server until this socket is closed.
	p, err = s.reply(ctx, joinRoom, roomPacket(joinRoom, id, s.userID))
	if err != nil {
		return GameOffer{}, err
	}
	if p.failure != 0 {
		s.drop()
		return GameOffer{}, refusal("Der Server hat die Partieanmeldung abgelehnt.")
	}
	offer := GameOffer{Server: s.state.Server, Connection: s.state.Connection, RoomID: s.state.RoomID,
		GameID: id, Name: name, Protected: protected, RelayName: s.state.Nickname}
	s.state.Published = &offer
	s.dirty = true
	return offer, nil
}

func (s *session) resolveGame(ctx context.Context, id int, games []Entry) (GameOffer, error) {
	if s.state.RoomID == 0 {
		return GameOffer{}, needRoom
	}
	if s.state.Published != nil {
		return GameOffer{}, refusal("Ziehe zuerst deine eigene Partie zurück.")
	}
	old, ok := find(games, id)
	if !ok {
		return GameOffer{}, ErrStale
	}
	if !takeTrafficSlot(s.traffic().resolves[:], s.client.times.now(), 15*time.Second) {
		return GameOffer{}, tooManyActions
	}
	if err := s.refresh(ctx); err != nil {
		return GameOffer{}, err
	}
	entry, ok := find(s.state.Games, id)
	if s.dirty || !ok || old != entry {
		return GameOffer{}, ErrStale
	}
	p, err := s.reply(ctx, connectGame, words(connectGame, v0, id))
	if err != nil {
		return GameOffer{}, err
	}
	relay, ok := encode(p.data)
	if p.failure != 0 || !validName(p.data) || !ok || len(relay) > maxRelayBytes {
		s.dirty = true
		return GameOffer{}, refusal("Die Partie ist nicht mehr verfügbar.")
	}
	return GameOffer{Server: s.state.Server, Connection: s.state.Connection, RoomID: s.state.RoomID,
		GameID: id, Name: entry.Name, Protected: entry.Protected, RelayName: p.data}, nil
}

func validChat(text string) bool {
	if len(text) == 0 || len(text) > maxChatLength*3 {
		return false
	}
	b, ok := encode(text)
	return ok && len(b) <= maxChatLength
}

func (s *session) sendChat(ctx context.Context, text string) error {
	if s.state.RoomID == 0 {
		return needRoom
	}
	if !validChat(text) {
		return refusal("Benutze 1–200 westeuropäische Zeichen für deine Chatnachricht.")
	}
	if err := s.reserveMessage(); err != nil {
		return err
	}
	if err := s.confirmRooms(ctx); err != nil {
		return err
	}
	p, err := s.reply(ctx, chat, messagePacket(s.userID, s.state.RoomID, s.state.Nickname, text))
	if err != nil {
		return err
	}
	if p.failure != 0 {
		return refusal("Der Server hat die Chatnachricht abgelehnt.")
	}
	s.appendChat(s.state.Nickname, text)
	return nil
}

func (s *session) appendChat(sender, text string) {
	if len(s.state.Chat) >= maxChatLines {
		s.state.Chat = s.state.Chat[1:]
	}
	s.state.Chat = append(s.state.Chat, ChatMessage{Sender: sender, Text: text})
}

// Notifications can appear between any two list items or before an ACK.
// Coalesce structural updates into one refresh on the next idle tick.
func (s *session) notify(p packet) bool {
	switch p.code {
	case login, createRoom, joinRoom, leaveRoom, disconnect, closeRoomOrGame, createGame:
		s.dirty = true
		s.roomDirty = true
	case chat:
		if strings.HasPrefix(p.data, "PRV:") {
			return s.receivePrivate(p)
		}
		if s.state.RoomID == 0 || p.value3 != s.state.RoomID || p.value0 == s.userID {
			return false
		}
		body, ok := strings.CutPrefix(p.data, "GRP:[ ")
		if !ok {
			return false
		}
		sender, text, ok := strings.Cut(body, " ]  ")
		if !ok || !validName(sender) || !validChat(text) {
			return false
		}
		s.appendChat(sender, text)
		s.state.ChatReceived++
		return true
	}
	return false
}
