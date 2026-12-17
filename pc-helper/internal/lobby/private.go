package lobby

import (
	"context"
	"strings"
)

// A PRV packet is addressed to one lobby user. IDs can be recycled, so
// require the exact name AND ID, without accepting ambiguous aliases.
func (s *session) privatePeer(id int, name string) bool {
	if s.state.RoomID == 0 || id <= 0 || id == s.userID || !validName(name) ||
		strings.EqualFold(name, s.state.Nickname) || strings.Contains(name, " ]  ") {
		return false
	}
	matched := false
	for _, e := range s.state.Players {
		if e.ID == id || strings.EqualFold(e.Name, name) {
			if matched || e.ID != id || e.Name != name {
				return false
			}
			matched = true
		}
	}
	return matched
}

func (s *session) appendPrivate(id int, peer, text string, outgoing bool) {
	s.privateSeq++
	if len(s.state.Private) >= maxChatLines {
		s.state.Private = s.state.Private[1:]
	}
	s.state.Private = append(s.state.Private, PrivateMessage{
		PeerID: id, Peer: peer, Text: text, Outgoing: outgoing, Seq: s.privateSeq,
	})
}

func (s *session) receivePrivate(p packet) bool {
	if p.value3 != s.userID || s.userID <= 0 || s.userID == s.state.RoomID {
		return false
	}
	body, ok := strings.CutPrefix(p.data, "PRV:[ ")
	if !ok {
		return false
	}
	sender, text, ok := strings.Cut(body, " ]  ")
	if !ok || !s.privatePeer(p.value0, sender) || !validChat(text) {
		return false
	}
	s.appendPrivate(p.value0, sender, text, false)
	return true
}

// SendPrivate never falls back to a room packet, even for a missing target.
// The selection is from the UI snapshot, not from the actor's later state.
func (c *Client) SendPrivate(ctx context.Context, connection uint64, roomID, peerID int, name, text string) error {
	text = trim(text)
	return c.do(ctx, func(ctx context.Context, s *session) error {
		if s.state.Connection != connection || s.state.RoomID != roomID || !s.privatePeer(peerID, name) {
			return ErrStale
		}
		if !validChat(text) {
			return refusal("Benutze 1–200 westeuropäische Zeichen für deine Privatnachricht.")
		}
		if strings.Contains(s.state.Nickname, " ]  ") {
			return refusal("Für Privatnachrichten brauchst du einen eindeutigen Spielernamen.")
		}
		// A stale recipient still costs a full list exchange. Reserve the
		// shared chat slot before requesting any of those lists.
		if err := s.reserveMessage(); err != nil {
			return err
		}
		if err := s.refresh(ctx); err != nil {
			return err
		}
		room, present := find(s.state.Rooms, roomID)
		_, roomCollision := find(s.state.Rooms, peerID)
		if s.dirty || !present || room.Name != s.state.RoomName || room.Protected ||
			roomCollision || !s.privatePeer(peerID, name) {
			return ErrStale
		}
		p, err := s.reply(ctx, chat, chatPacket("PRV:", s.userID, peerID, s.state.Nickname, text))
		if err != nil {
			return err
		}
		if p.failure != 0 {
			return refusal("Der Server hat die Privatnachricht abgelehnt.")
		}
		s.appendPrivate(peerID, name, text, true)
		return nil
	})
}
