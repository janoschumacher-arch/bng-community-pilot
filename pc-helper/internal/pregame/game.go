package pregame

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	firstTeam    = 1128
	teamSize     = 264
	gameMaxTeams = 6
	gameSeed     = 3160
	crateItems   = 3165
	clearByte    = -1
	preserveByte = -2
	fixedFive    = -3
)

// Conversion tables for the local 0x500 engine format, shared conceptually
// with the Android NativeFinalGame implementation. The wire and engine use
// different item numbers, field order, padding and precisions.
var inventoryIndex = [...]int{1, 2, 5, 6, 7, 34, 8, 37, 9, 10, 11, 12, 13, 14, 15, 17, 18, 38, 21,
	22, 23, 24, 27, 26, 28, 16, 32, 29, 30, 31, 19, 41, 42, 3, 25, 4, 20, 33}
var compactItems = [...][]int{{0, 1, 7, 5, 3, 2, 8, 9, 10, 16, preserveByte},
	{1, 1, 7, 5, clearByte, 2, 8, 9, 10, 12, 13, 14, 15},
	{33, 1, 7, 5, 3, 2, 8, 9, 10, 16, preserveByte, 18, preserveByte, 19, clearByte, 20, 21},
	{35, 1, 7, 5, clearByte, 2, 8, 9, 10, 12, 13, 14, 15},
	{2, 1, 7, 5, 3, 2, 8, 9, 10, 22, 16},
	{3, 1, 7, 5, 3, 2, 8, 9, 10, 22, 16, 18, preserveByte, 19, clearByte, 20, 21},
	{4, 1, 7, 5, 3, 2, 8, 9, 10, 22, 16, 18, preserveByte, 19, clearByte, 20, 21},
	{6, 1, 7, 5, clearByte, 2, 8, 9, 10, 22, preserveByte, 12, 13, 14, 15, 18, preserveByte, 19, clearByte, 20, 21},
	{8, 1, 7, 5, 3, 2, 8, 9, 10, 6, 40},
	{9, 1, 7, 5, 3, 2, 8, 9, 10, 6, 40},
	{10, 1, 7, 5, 3, 2, 8, 9, 10, 6, 40},
	{11, 1, 7, 5, 3, 2, 8, 9, 10, 6, 40},
	{12, 1, 7, 5, 3, 2, 26, 27, 28, 29, preserveByte},
	{13, 1, 7, 5, 3, 2, 31, 32, 30, 34, 35},
	{14, 1, 7, 5, 3, 2, 26, 27, 28, 36, 37, 8, preserveByte},
	{25, 1, 7, 5, 3, 2, 26, 27, 28},
	{15, 1, 7, 5, 3, 2, 8, 9, 10, 22},
	{16, 1, 7, 5, 3, 2, 8, 9, 10, fixedFive},
	{30, 1, 7, 5, 3, 2, 8, 9, 10, 22},
	{36, 1, 7, 5, 3, 2, 8, 9, 10, 22},
	{18, 1, 7, 5, clearByte, 2, 39, 9, 10, 38, preserveByte},
	{19, 1, 7, 5, clearByte, 2, 39, 9, 10, 38, preserveByte, 12, 13, 14, 15},
	{20, 1, 7, 5, clearByte, 2, 39, 9, 10, 38, 23, 25, 24},
	{21, 1, 7, 5, clearByte, 2, 39, 9, 10, 38, preserveByte},
	{34, 1, 7, 5, 3, 2, 26, 27, 28, 36, 37},
	{23, 1, 7, 5, 3, 2, 26, 27, 28, 36, 37},
	{22, 1, 7, 5, clearByte, 2},
	{24, 1, 7, 5, 3, 2, 26, 28},
	{27, 1, 7, 5, 3, 2},
	{28, 1, 7, 5, 3, 2},
	{29, 1, 7, 5, 3, 2, 16},
	{26, 1, 7, 5, clearByte, 2, preserveByte},
	{37, 1, 7, 5, 3, 2, 8, 9, 10, 16, preserveByte, 18, preserveByte, 19, clearByte, 20, 21},
	{5, 1, 7, 5, 3, 2, 8, 9, 10, 22, 16},
	{7, 1, 7, 5, 3, 2, 8, 9, 10, 23, 25, 24, preserveByte},
	{17, 1, 7, 5, 3, 2, 8, 9, 10, 22, preserveByte, 18, preserveByte, 19, clearByte, 20, 21},
	{31, 1, 7, 5, 3, 2, 8, 9, 10},
	{32, 1, 7, 5, 3, 2, 8, 9, 10, 22, preserveByte}}
var byteOptions = [...][2]int{{3124, 0x4c}, {3125, 0x30}, {3126, 0x34}, {3127, 0x38}, {3128, 0x18},
	{3129, 0x2c}, {3132, 0x24}, {3133, 0x08}, {3134, 0x0c}, {3140, 0x14},
	{3141, 0x10}, {3143, 0x5c}, {3145, 0x64}, {3146, 0x60}, {3147, 0x6c},
	{3148, 0x3c}, {3149, 0x40}, {3151, 0x44}, {3142, 0x7c}, {3152, 0x54},
	{2714, 0x1c}, {3154, 0x74}, {3150, 0x78}}

func gameHeader(g []byte) bool {
	return len(g) == gameBytes && string(g[:4]) == "GAME" && le.Uint32(g[4:]) == gameBytes && le.Uint32(g[8:]) == 0x500
}

func initialGame() ([]byte, error) {
	g := make([]byte, gameBytes)
	copy(g, "GAME")
	le.PutUint32(g[4:], gameBytes)
	le.PutUint32(g[8:], 0x500)
	copy(g[12:], "NoPirates:Worms2")
	le.PutUint16(g[2718:], 200)
	le.PutUint16(g[2720:], 120)
	g[3153] = 2
	if _, err := rand.Read(g[gameSeed : gameSeed+4]); err != nil {
		return nil, err
	}
	for i := 0; i < 9; i++ {
		g[crateItems+i] = byte(3 + i)
	}
	g[3181] = 9
	setLocalPaths(g)
	return g, nil
}

// Remote roster bytes never select local game files.
func setLocalPaths(g []byte) {
	clear(g[3182:3279])
	copy(g[3182:], "data\\land.dat")
	g[3230] = 1
	copy(g[3231:], "Saves\\Last.dat")
}

func isSpeech(folder, name string) bool {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, ":/\\") || !filepath.IsLocal(name) {
		return false
	}
	info, err := os.Stat(filepath.Join(folder, "DATA", "WAV", "Speech", name))
	return err == nil && info.IsDir()
}

func friction(folder, theme string) (byte, error) {
	if !mediaName.MatchString(theme) || !filepath.IsLocal(theme) {
		return 0, errLevel
	}
	b, err := readFile(filepath.Join(folder, "DATA", "LEVEL", theme, "friction.txt"), 64)
	if err != nil {
		return 0, errors.New("Das Kartenthema fehlt im lokalen Spielordner.")
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 8)
	if err != nil {
		return 0, errors.New("Der Reibungswert der Karte ist ungültig.")
	}
	return byte(n), nil
}

func (s *Session) prepareGame() ([]byte, error) {
	if !s.complete() || !gameHeader(s.game) || s.game[268] != 1 || s.game[1127] > 1 {
		return nil, errRoster
	}
	if err := s.validateRules(); err != nil {
		return nil, err
	}
	f, err := friction(s.cfg.GameFolder, s.level.Theme)
	if err != nil {
		return nil, err
	}
	g := append([]byte(nil), s.game...)
	setLocalPaths(g)
	g[268] = 2
	if s.cfg.Hosting {
		if err := writeText(g[286:335], s.host.address); err != nil {
			return nil, err
		}
		g[3164] = 0
	} else {
		g[3164] = 1
	}
	if err := writeText(g[335:352], s.guest.name); err != nil {
		return nil, err
	}
	if err := writeText(g[352:401], s.guest.address); err != nil {
		return nil, err
	}
	if err := s.putTeams(g); err != nil {
		return nil, err
	}
	applyItems(g, s.items)
	applyOptions(g, s.options, byte(s.slots[4]), f)
	shuffle(g)
	return g, nil
}

func (s *Session) putTeams(g []byte) error {
	g[1127] = byte(len(s.teams))
	var seen [2]int
	for i, t := range s.teams {
		owner := 0
		if t.owner == s.guest.id {
			owner = 1
		} else if t.owner != s.host.id {
			return errRoster
		}
		if seen[owner] >= s.perPlayer() {
			return errRoster
		}
		seen[owner]++
		base := firstTeam + i*teamSize
		if err := writeGameTeam(g[base:base+teamSize], s.cfg.GameFolder, byte(owner), t); err != nil {
			return err
		}
	}
	setGameTeamVitals(g, byte(s.slots[3]), le.Uint16(s.options[0x70:]))
	return nil
}

func writeGameSpeech(field []byte, folder, name string) error {
	var voice [35]byte
	if err := writeText(voice[:], name); err != nil {
		return err
	}
	copy(field, voice[:32])
	if !isSpeech(folder, name) {
		// A leading NUL makes the original loader use the default bank.
		field[0] = 0
	}
	return nil
}

func writeGameTeam(record []byte, folder string, controller byte, t team) error {
	record[0] = controller
	if err := writeText(record[2:19], t.name); err != nil {
		return err
	}
	clear(record[68:102])
	if err := writeGameSpeech(record[68:100], folder, t.speech); err != nil {
		return err
	}
	for k, worm := range t.worms {
		start := 104 + k*20
		if err := writeText(record[start:start+17], worm); err != nil {
			return err
		}
	}
	return nil
}

func setGameTeamVitals(g []byte, worms byte, health uint16) {
	for i := 0; i < gameMaxTeams; i++ {
		base := firstTeam + i*teamSize
		g[base+262] = worms
		for w := 0; w < 8; w++ {
			le.PutUint16(g[base+102+w*20:], health)
		}
	}
}

func quantity(v byte) byte {
	if v == 10 {
		return 255
	}
	return v
}

func applyItems(g, data []byte) {
	var stock [49]byte
	stock[45], stock[46] = 255, 255
	for row, idx := range inventoryIndex {
		stock[idx] = quantity(data[row*42])
	}
	for i := 0; i < gameMaxTeams; i++ {
		copy(g[firstTeam+i*teamSize+19:], stock[:])
	}
	offset := 2724
	for _, layout := range compactItems {
		row := layout[0] * 42
		for _, field := range layout[1:] {
			switch field {
			case clearByte:
				g[offset] = 0
			case fixedFive:
				g[offset] = 5
			case preserveByte:
			case 2:
				g[offset] = quantity(data[row+field])
			default:
				g[offset] = data[row+field]
			}
			offset++
		}
	}
}

func applyOptions(g, o []byte, rule, friction byte) {
	for _, field := range byteOptions {
		g[field[0]] = o[field[1]]
	}
	g[3144] = o[0x68] * 20
	g[2722] = 0
	if le.Uint32(o[0x50:]) == 0 {
		g[2722] = 1
	}
	le.PutUint16(g[3130:], le.Uint16(o[0x28:]))
	le.PutUint16(g[3136:], le.Uint16(o)*60)
	le.PutUint16(g[3138:], le.Uint16(o[4:]))
	limit := uint16(400)
	if le.Uint32(o[0x48:]) == 0 {
		limit = 4000
	}
	le.PutUint16(g[3156:], limit)
	g[2715], g[2716] = 100, friction
	if le.Uint32(o[0x20:]) != 0 {
		g[2716] = 101 - 2*o[0x20]
	}
	g[3153], g[3279], g[3282] = rule, 5, 1
}

// Draws must match the Windows CRT exactly, including equal-index swaps.
// Slot order is the confirmation order before the shuffle, not host first.
func shuffle(g []byte) {
	seed := le.Uint32(g[gameSeed:])
	next := func(n int) int {
		seed = seed*214013 + 2531011
		return int(seed>>16&32767) % n
	}
	count := int(g[1127])
	for i := 0; i < 12; i++ {
		a, b := firstTeam+next(count)*teamSize, firstTeam+next(count)*teamSize
		for j := 0; j < teamSize; j++ {
			g[a+j], g[b+j] = g[b+j], g[a+j]
		}
	}
	n := min(int(g[3181]), 8)
	g[3181] = byte(n)
	for i := 0; i < n; i++ {
		a, b := crateItems+next(n), crateItems+next(n)
		g[a], g[b] = g[b], g[a]
	}
}
