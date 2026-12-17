package lobby

import (
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"unicode"
)

// The two community servers use the same little-endian packet format as
// NativeLobbyClient.java. Field 10 precedes the variable-sized fields.
const (
	listRooms       = 200
	listItem        = 350
	listEnd         = 351
	listUsers       = 400
	listGames       = 500
	login           = 600
	createRoom      = 700
	joinRoom        = 800
	leaveRoom       = 900
	disconnect      = 1000
	closeRoomOrGame = 1100
	createGame      = 1200
	chat            = 1300
	connectGame     = 1326

	v0           = 1
	v1           = 2
	v2           = 4
	v3           = 8
	v4           = 16
	lengthFlag   = 32
	dataFlag     = 64
	errorFlag    = 128
	nameFlag     = 256
	sessionFlag  = 512
	v10          = 1024
	payloadFlags = lengthFlag | dataFlag

	maxPackets    = 1024
	maxPayload    = 4096
	nameBytes     = 20
	sessionBytes  = 50
	maxRelayBytes = 16
	maxChatLines  = 50
	maxChatLength = 200
)

var errProtocol = errors.New("Die Lobby hat ungültige Daten gesendet.")

// Keep pc-helper free of external dependencies. These are the only bytes
// where Windows-1252 differs from a direct Latin-1 conversion. Unassigned
// code points cannot be used for an identity.
const cp1252 = "€\uFFFD‚ƒ„…†‡ˆ‰Š‹Œ\uFFFDŽ\uFFFD\uFFFD‘’“”•–—˜™š›œ\uFFFDžŸ"

func encode(text string) ([]byte, bool) {
	b := make([]byte, 0, len(text))
	for _, r := range text {
		if unicode.IsControl(r) || r == '\uFFFD' {
			return nil, false
		}
		if r <= 0xff {
			b = append(b, byte(r))
			continue
		}
		found := false
		value := byte(0x80)
		for _, c := range cp1252 {
			if r == c {
				b = append(b, value)
				found = true
				break
			}
			value++
		}
		if !found {
			return nil, false
		}
	}
	return b, true
}

func decode(data []byte) string {
	var b strings.Builder
	for _, v := range data {
		if v == 0 {
			break
		}
		if v >= 0x80 && v < 0xa0 {
			b.WriteRune([]rune(cp1252)[int(v)-0x80])
		} else {
			b.WriteRune(rune(v))
		}
	}
	return b.String()
}

func trim(text string) string { return strings.Trim(text, " \t\r\n\v\f") }

func validName(text string) bool {
	if len(text) == 0 || len(text) > 3*(nameBytes-1) || trim(text) != text {
		return false
	}
	b, ok := encode(text)
	return ok && len(b) < nameBytes
}

type packet struct {
	code, value0, value1, value3, failure int
	data, name                            string
	nation, access                        int
}

func readPacket(in io.Reader) (packet, error) {
	var p packet
	p.failure = -1
	var buf [4]byte
	read := func() (int, error) {
		_, err := io.ReadFull(in, buf[:])
		return int(int32(binary.LittleEndian.Uint32(buf[:]))), err
	}
	var err error
	if p.code, err = read(); err != nil {
		return p, err
	}
	flags, err := read()
	if err != nil {
		return p, err
	}
	if flags & ^0x7ff != 0 || (flags&lengthFlag != 0) != (flags&dataFlag != 0) {
		return p, errProtocol
	}
	for _, bit := range [...]int{v0, v1, v2, v3, v4, v10} {
		if flags&bit == 0 {
			continue
		}
		x, err := read()
		if err != nil {
			return p, err
		}
		switch bit {
		case v0:
			p.value0 = x
		case v1:
			p.value1 = x
		case v3:
			p.value3 = x
		}
	}
	if flags&dataFlag != 0 {
		n, err := read()
		if err != nil {
			return p, err
		}
		if n < 0 || n > maxPayload {
			return p, errProtocol
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(in, b); err != nil {
			return p, err
		}
		p.data = decode(b)
	}
	if flags&errorFlag != 0 {
		if p.failure, err = read(); err != nil {
			return p, err
		}
	}
	if flags&nameFlag != 0 {
		var b [nameBytes]byte
		if _, err := io.ReadFull(in, b[:]); err != nil {
			return p, err
		}
		p.name = decode(b[:])
	}
	if flags&sessionFlag != 0 {
		var b [sessionBytes]byte
		if _, err := io.ReadFull(in, b[:]); err != nil {
			return p, err
		}
		p.nation, p.access = int(b[8]), int(b[12])
	}
	return p, nil
}

func words(xs ...int) []byte {
	data := make([]byte, 0, 4*len(xs))
	for _, x := range xs {
		data = binary.LittleEndian.AppendUint32(data, uint32(x))
	}
	return data
}

// Callers validate names and the relay alias before constructing an announcement.
func named(code int, name string, relay string, room int, protected bool, nation int) []byte {
	flags := v1 | v4 | payloadFlags | nameFlag | sessionFlag
	var b []byte
	var kind byte
	switch code {
	case createGame:
		alias, _ := encode(relay)
		b = words(code, flags|v2, 0, room, 0x800, len(alias)+1)
		b = append(append(b, alias...), 0)
		kind = 4
	case login, createRoom:
		b = words(code, flags, 0, 0, 0)
		kind = 5
		if code == createRoom {
			kind = 1
		}
	}
	encoded, _ := encode(name)
	var n [nameBytes]byte
	copy(n[:], encoded)
	b = append(b, n[:]...)
	var session [sessionBytes]byte
	copy(session[:], words(0x17171717, 0x02010101))
	copy(session[8:], []byte{byte(nation), 49, 49, kind, 1, 1})
	if protected {
		session[12] = 2
	}
	return append(b, session[:]...)
}

func roomPacket(code, room, user int) []byte {
	return words(code, v2|v10, room, user)
}

func messagePacket(user, room int, nick, text string) []byte {
	return chatPacket("GRP:", user, room, nick, text)
}

func chatPacket(prefix string, user, destination int, nick, text string) []byte {
	payload, _ := encode(prefix + "[ " + nick + " ]  " + text)
	body := words(chat, v0|v3|payloadFlags, user, destination, len(payload)+1)
	return append(append(body, payload...), 0)
}
