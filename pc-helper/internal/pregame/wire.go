package pregame

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"bngpilot/pc-helper/internal/w2file"
)

const (
	activateComputer = 1
	guestHello       = 4
	roster           = 5
	playerAdded      = 6
	teamAdded        = 10
	teamRequest      = 12
	roundLaunch      = 14
	slotState        = 22
	weaponSettings   = 24
	optionSettings   = 25
	teamInUse        = 26
	startCheck       = 27
	startCheckAck    = 28
	generateTerrain  = 29
	terrainReady     = 30
	landscapePreview = 1050

	maxMessage    = 65536
	rosterBytes   = 4318
	teamBytes     = 200
	teamSaveBytes = 412
	gameBytes     = 3284
	nameBytes     = 17
	playerBytes   = 76
	optionsBytes  = 128
	itemBytes     = 38 * 42
)

var (
	le        = binary.LittleEndian
	errPacket = errors.New("Ungültige Daten in der Spielvorbereitung.")
	errRoster = errors.New("Die Aufstellung passt nicht zu einem Duell mit zwei Spielern.")
	errTeam   = errors.New("Die Teamdaten konnten nicht übernommen werden.")
	errName   = errors.New("Ungültiger oder zu langer Name für Worms 2.")
)

// 32-bit wire identifiers are unsigned even on 32-bit Windows.
func packet(kind uint32, size int) []byte {
	data := make([]byte, size)
	le.PutUint32(data, kind)
	return data
}

func signal(kind, id uint32) []byte {
	data := packet(kind, 8)
	le.PutUint32(data[4:], id)
	return data
}

func payload(kind uint32, value []byte) []byte {
	return append(packet(kind, 4), value...)
}

func launchMessage() ([]byte, error) {
	data := packet(roundLaunch, 20)
	if _, err := rand.Read(data[4:]); err != nil {
		return nil, err
	}
	// GUID's first three fields use little-endian byte order.
	data[11] = (data[11] & 15) | 0x40
	data[12] = (data[12] & 63) | 0x80
	return data, nil
}

func readFile(path string, limit int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, errPacket
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(data) > limit {
		return nil, errPacket
	}
	return data, nil
}

func text(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return w2file.Decode(b)
}

var encode1252 = func() map[rune]byte {
	table := make(map[rune]byte)
	for i := 32; i < 256; i++ {
		r := []rune(w2file.Decode([]byte{byte(i)}))[0]
		if !unicode.IsControl(r) && r != '\uFFFD' {
			table[r] = byte(i)
		}
	}
	return table
}()

func writeText(dst []byte, value string) error {
	clear(dst)
	i := 0
	for _, r := range value {
		b, ok := encode1252[r]
		if !ok || i >= len(dst)-1 {
			return errName
		}
		dst[i] = b
		i++
	}
	return nil
}

type player struct {
	id            uint32
	nation        byte
	name, address string
}

func (p player) message(kind uint32) ([]byte, error) {
	data := packet(kind, playerBytes)
	le.PutUint32(data[4:], p.id)
	data[8] = p.nation
	if p.id == 0 || strings.TrimSpace(p.name) == "" || p.address == "" ||
		writeText(data[9:26], p.name) != nil || writeText(data[26:74], p.address) != nil {
		return nil, errName
	}
	return data, nil
}

func decodePlayer(data []byte) (player, error) {
	if len(data) != playerBytes {
		return player{}, errPacket
	}
	p := player{le.Uint32(data[4:]), data[8], text(data[9:26]), text(data[26:74])}
	_, err := p.message(guestHello)
	return p, err
}

type team struct {
	owner  uint32
	name   string
	speech string
	worms  [8]string
	index  uint32
}

func (t team) message(kind uint32) ([]byte, error) {
	data := packet(kind, teamBytes)
	le.PutUint32(data[4:], t.owner)
	if strings.TrimSpace(t.name) == "" || writeText(data[8:25], t.name) != nil ||
		writeText(data[161:196], t.speech) != nil {
		return nil, errTeam
	}
	for i, w := range t.worms {
		if writeText(data[25+i*17:42+i*17], w) != nil {
			return nil, errTeam
		}
	}
	le.PutUint32(data[196:], t.index)
	return data, nil
}

func decodeTeam(data []byte) (team, error) {
	if len(data) != teamBytes {
		return team{}, errPacket
	}
	t := team{owner: le.Uint32(data[4:]), name: text(data[8:25]), speech: text(data[161:196]), index: le.Uint32(data[196:])}
	for i := range t.worms {
		t.worms[i] = text(data[25+i*17 : 42+i*17])
	}
	_, err := t.message(teamAdded)
	return t, err
}

func savedTeam(record []byte, index uint32) team {
	// PC records have 20 bytes per name. The network format has 16 plus NUL.
	field := func(offset, width int) string {
		return strings.ReplaceAll(text(record[offset:offset+width]), "\uFFFD", "?")
	}
	t := team{index: index, name: field(2, 16), speech: field(68, 34)}
	for i := range t.worms {
		t.worms[i] = field(104+i*20, 16)
	}
	return t
}

func readTeams(folder string) ([]team, error) {
	data, err := readFile(filepath.Join(folder, "TEAMS", "W2TEAM.ST1"), 65536)
	if err != nil || len(data)%teamSaveBytes != 0 {
		return nil, errors.New("Die lokale Teamdatei W2TEAM.ST1 fehlt oder ist beschädigt.")
	}
	var teams []team
	for base := 0; base < len(data); base += teamSaveBytes {
		t := savedTeam(data[base:base+teamSaveBytes], uint32(base/teamSaveBytes))
		if t.name != "" {
			if _, err := t.message(teamRequest); err != nil {
				return nil, err
			}
			teams = append(teams, t)
		}
	}
	return teams, nil
}

func teamNames(teams []team) []string {
	names := make([]string, len(teams))
	for i, t := range teams {
		names[i] = t.name
	}
	return names
}

// LoadTeams returns display names in the same order as ChooseTeam's indices.
func LoadTeams(gameFolder string) ([]string, error) {
	teams, err := readTeams(gameFolder)
	if err != nil {
		return nil, err
	}
	return teamNames(teams), nil
}

func hostRoster(host player, game []byte) ([]byte, error) {
	data := packet(roster, rosterBytes)
	le.PutUint32(data[4:], rosterBytes)
	copy(data[8:], game)
	data[8+268] = 1
	clear(data[8+269 : 8+1127])
	for _, at := range []int{8 + 269, 3390} {
		if writeText(data[at:at+17], host.name) != nil || writeText(data[at+17:at+66], host.name) != nil {
			return nil, errName
		}
	}
	le.PutUint32(data[3316:], 1)
	data[3320] = host.nation
	le.PutUint32(data[3334:], host.id)
	return data, nil
}

func decodeRoster(data []byte, id uint32, expected string) ([]byte, player, *team, error) {
	if len(data) != rosterBytes || le.Uint32(data[4:]) != rosterBytes {
		return nil, player{}, nil, errPacket
	}
	game := bytes.Clone(data[8 : 8+gameBytes])
	if !gameHeader(game) || game[268] != 1 || game[1127] > 1 {
		return nil, player{}, nil, errRoster
	}
	host := player{id: id, nation: data[3320], name: text(game[269:286]), address: text(game[286:335])}
	repeated := text(data[3390:3407])
	if !strings.EqualFold(expected, host.name) || (repeated != "" && !strings.EqualFold(repeated, host.name)) {
		return nil, player{}, nil, errors.New("Der Gastgeber stimmt nicht mit dem gewählten Angebot überein.")
	}
	if host.address == "" {
		return nil, player{}, nil, errRoster
	}
	if game[1127] == 0 {
		return game, host, nil, nil
	}
	if game[1128] != 0 || game[1130] == 0 {
		return nil, player{}, nil, errRoster
	}
	first := savedTeam(game[1128:1128+264], le.Uint32(data[8+gameBytes:]))
	first.owner = id
	if _, err := first.message(teamAdded); err != nil {
		return nil, player{}, nil, err
	}
	return game, host, &first, nil
}

type slots [6]uint32

func (s slots) message() []byte {
	data := packet(slotState, 28)
	for i, v := range s {
		le.PutUint32(data[4+i*4:], v)
	}
	return data
}

func decodeSlots(data []byte) (slots, error) {
	var s slots
	if len(data) != 28 {
		return s, errPacket
	}
	for i := range s {
		s[i] = le.Uint32(data[4+i*4:])
	}
	if s[3] < 1 || s[3] > 8 || s[4] > 255 {
		return slots{}, errRoster
	}
	return s, nil
}
