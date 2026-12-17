package pregame

import (
	"bytes"
	"compress/flate"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	Width     = 1920
	Height    = 696
	maskBytes = Width * Height / 8
	imgHeader = 15
	maxLevel  = 22 + 5*256 + 5 + maskBytes
)

var (
	mediaName = regexp.MustCompile("^[a-zA-Z0-9_'-]{1,24}$")
	levelName = regexp.MustCompile("(?i)^[a-z0-9][a-z0-9 _.-]{0,40}\\.lev$")
	errLevel  = errors.New("Die Karte ist beschädigt oder hat ein nicht unterstütztes Format.")
	errSize   = errors.New("Die Karte ist für die Online-Übertragung zu groß.")
)

type landscape struct {
	Terrain
	name string
	key  string // Local picker entry, never transmitted to another player.
	wire []byte
}

// GeneratorTerrain only exposes parameters for /generate, never /grafitti.
func (s *Session) GeneratorTerrain() (Terrain, bool) {
	t := s.level.Terrain
	if s.level.name == "" || len(t.Grafitti) != 0 || !t.valid() {
		return Terrain{}, false
	}
	return t, true
}

// SameGenerator compares the full input, including the random draw, and
// never treats a custom IMG as a generated landscape.
func (t Terrain) SameGenerator(other Terrain) bool {
	return len(t.Grafitti) == 0 && t.same(other)
}

// PreviewTerrain returns the inputs accepted by readSettings or fromHost
// after local media validation. The peer supplies no filename or picker key.
func (s *Session) PreviewTerrain() (Terrain, bool) {
	if s.level.name == "" {
		return Terrain{}, false
	}
	return s.level.Terrain.CloneForPreview()
}

// CloneForPreview keeps the session, asynchronous job and caller independent.
func (t Terrain) CloneForPreview() (Terrain, bool) {
	if !t.valid() || !filepath.IsLocal(t.Theme) || !filepath.IsLocal(t.Water) {
		return Terrain{}, false
	}
	if img := t.Grafitti; len(img) != 0 {
		if len(img) != imgHeader+maskBytes || string(img[:4]) != "IMG\x1a" || le.Uint32(img[4:]) != uint32(len(img)) ||
			img[8] != 0 || le.Uint16(img[9:]) != 1 || le.Uint16(img[11:]) != Width || le.Uint16(img[13:]) != Height ||
			!usableMask(img[imgHeader:]) {
			return Terrain{}, false
		}
		t.Grafitti = bytes.Clone(img)
	}
	return t, true
}

// SamePreview includes every generator field and the complete IMG, even
// pixels that will not be visible in the downscaled preview.
func (t Terrain) SamePreview(other Terrain) bool {
	return t.same(other)
}

func (t Terrain) same(other Terrain) bool {
	return t.Theme == other.Theme && t.Water == other.Water && t.Seed == other.Seed &&
		t.Variation == other.Variation && t.A == other.A && t.B == other.B && t.C == other.C &&
		bytes.Equal(t.Grafitti, other.Grafitti)
}

func (t Terrain) valid() bool {
	return mediaName.MatchString(t.Theme) && mediaName.MatchString(t.Water) &&
		t.A >= 0 && t.A <= 100 && t.B >= 0 && t.B <= 100 && t.C >= 0 && t.C <= 100
}

func (t Terrain) checkMedia(folder string) error {
	if !t.valid() || !filepath.IsLocal(t.Water) {
		return errLevel
	}
	if _, err := friction(folder, t.Theme); err != nil {
		return err
	}
	if f, err := os.Lstat(filepath.Join(folder, "DATA", "WATER", t.Water)); err != nil || !f.IsDir() {
		return errors.New("Für die Karte fehlt das Wasser im lokalen Spielordner.")
	}
	return nil
}

func usableMask(mask []byte) bool {
	return len(mask) == maskBytes && bytes.Count(mask, []byte{0}) != maskBytes && bytes.Count(mask, []byte{255}) != maskBytes
}

func (t Terrain) codes() (string, string) {
	return fmt.Sprintf("%08X%02X%02X", uint32(t.Seed), t.B, t.A), fmt.Sprintf("%08X", uint32(t.Variation))
}

func (t Terrain) message(code, gen string) ([]byte, error) {
	if !t.valid() {
		return nil, errLevel
	}
	data := packet(landscapePreview, 29)
	for i, v := range []int{t.Seed, t.Variation, t.A, t.B, t.C} {
		le.PutUint32(data[8+i*4:], uint32(v))
	}
	data[28] = 1
	for _, field := range []string{t.Theme, t.Water, code, gen} {
		data = le.AppendUint32(data, uint32(len(field)))
		data = append(data, field...)
	}
	data = le.AppendUint32(data, 0) // the first preview is optional
	if len(t.Grafitti) == 0 {
		return finishLandscape(le.AppendUint32(data, 0))
	}
	if len(t.Grafitti) != imgHeader+maskBytes || !usableMask(t.Grafitti[imgHeader:]) {
		return nil, errLevel
	}
	runs, err := encodeRuns(t.Grafitti[imgHeader:])
	if err != nil {
		return nil, err
	}
	data = le.AppendUint32(data, uint32(len(runs)))
	data = le.AppendUint32(data, Width)
	data = le.AppendUint32(data, Height)
	return finishLandscape(append(data, runs...))
}

func finishLandscape(data []byte) ([]byte, error) {
	if len(data) > maxMessage {
		return nil, errSize
	}
	le.PutUint32(data[4:], uint32(len(data)))
	return data, nil
}

// LAN and online pregame use alternating solid/empty runs, starting solid.
// IMG is little-bit first, in contrast to the local LEV's big-bit order.
func encodeRuns(mask []byte) ([]byte, error) {
	var runs []byte
	solid := true
	count := uint64(0)
	for _, b := range mask {
		for bit := 0; bit < 8; bit++ {
			next := b&(1<<bit) != 0
			if next != solid {
				runs = binary.AppendUvarint(runs, count)
				if len(runs) > maxMessage {
					return nil, errSize
				}
				count = 0
				solid = next
			}
			count++
		}
	}
	return binary.AppendUvarint(runs, count), nil
}

func newImage() []byte {
	img := make([]byte, imgHeader+maskBytes)
	copy(img, "IMG\x1a")
	le.PutUint32(img[4:], uint32(len(img)))
	le.PutUint16(img[9:], 1)
	le.PutUint16(img[11:], Width)
	le.PutUint16(img[13:], Height)
	return img
}

func decodeRuns(runs []byte) ([]byte, error) {
	img := newImage()
	pos := 0
	solid := true
	for i := 0; i < len(runs); {
		count, n := binary.Uvarint(runs[i:])
		if n <= 0 || n > 3 || count > uint64(Width*Height-pos) || (count == 0 && i != 0) {
			return nil, errLevel
		}
		end := pos + int(count)
		if solid {
			for p := pos; p < end; p++ {
				img[imgHeader+p/8] |= 1 << (p & 7)
			}
		}
		pos = end
		i += n
		solid = !solid
	}
	if pos != Width*Height || !usableMask(img[imgHeader:]) {
		return nil, errLevel
	}
	return img, nil
}

func decodeLandscape(data []byte) (landscape, error) {
	var l landscape
	if len(data) < 53 || len(data) > maxMessage || int(le.Uint32(data[4:])) != len(data) || data[28] != 1 {
		return l, errLevel
	}
	for i, v := range []*int{&l.Seed, &l.Variation, &l.A, &l.B, &l.C} {
		*v = int(int32(le.Uint32(data[8+i*4:])))
	}
	rest := data[29:]
	var fields [4]string
	for i := range fields {
		if len(rest) < 4 {
			return l, errLevel
		}
		n := le.Uint32(rest)
		rest = rest[4:]
		if n > 255 || n > uint32(len(rest)) {
			return l, errLevel
		}
		fields[i] = text(rest[:n])
		rest = rest[n:]
	}
	l.Theme = strings.ToUpper(fields[0])
	l.Water = strings.ToUpper(fields[1])
	if !l.valid() {
		return l, errLevel
	}
	for i := 0; i < 2; i++ {
		if len(rest) < 4 {
			return l, errLevel
		}
		n := le.Uint32(rest)
		rest = rest[4:]
		if n == 0 {
			continue
		}
		if len(rest) < 8 || n > uint32(len(rest)-8) || le.Uint32(rest) == 0 || le.Uint32(rest[4:]) == 0 {
			return l, errLevel
		}
		if i == 1 {
			if le.Uint32(rest) != Width || le.Uint32(rest[4:]) != Height {
				return l, errLevel
			}
			var err error
			l.Grafitti, err = decodeRuns(rest[8 : 8+n])
			if err != nil {
				return l, err
			}
		}
		rest = rest[8+n:]
	}
	if len(rest) != 0 {
		return l, errLevel
	}
	l.name = l.Theme
	l.wire = bytes.Clone(data)
	return l, nil
}

func generated(name string, t Terrain) (landscape, error) {
	msg, err := t.message(t.codes())
	return landscape{Terrain: t, name: name, wire: msg}, err
}

// LoadTerrain resolves a local LEV or generator preset. No supplied path is used.
func LoadTerrain(gameFolder, name string) (Terrain, error) {
	l, err := loadMap(gameFolder, name)
	return l.Terrain, err
}

func loadMap(folder, name string) (landscape, error) {
	switch name {
	case "Gulf":
		return generated(name, Terrain{Theme: "GULF", Water: "BLUE", Seed: -2125475754, Variation: 26975, A: 20, B: 99, C: 50})
	case "Cheese":
		return generated(name, Terrain{Theme: "CHEESE", Water: "PURPLE", Seed: -379269994, Variation: 14235, A: 96, B: 39, C: 100})
	case "Random":
		var b [6]byte
		if _, err := rand.Read(b[:]); err != nil {
			return landscape{}, err
		}
		return generated("Zufallskarte", Terrain{Theme: "GULF", Water: "BLUE", Seed: int(int32(le.Uint32(b[:]))), Variation: int(le.Uint16(b[4:]) & 32767), A: 20, B: 80, C: 50})
	}
	if !levelName.MatchString(name) || !filepath.IsLocal(name) {
		return landscape{}, errLevel
	}
	file, err := readFile(filepath.Join(folder, "LEVELS", name), 1<<20)
	if err != nil {
		return landscape{}, errors.New("Die gewählte Karte fehlt oder ist nicht lesbar.")
	}
	return parseLevel(name, file)
}

// The original frontend stores deflate data in gzip framing with a nonstandard
// checksum. Bound the decompression and validate both the stream and the mask.
func parseLevel(name string, file []byte) (landscape, error) {
	var l landscape
	if len(file) < 19 || string(file[:4]) != "\x1f\x8b\x08\x00" {
		return l, errLevel
	}
	size := le.Uint32(file[len(file)-4:])
	if size < 27 || size > maxLevel {
		return l, errLevel
	}
	r := bytes.NewReader(file[10 : len(file)-8])
	z := flate.NewReader(r)
	raw, err := io.ReadAll(io.LimitReader(z, int64(size)+1))
	z.Close()
	if err != nil || len(raw) != int(size) || r.Len() != 0 {
		return l, errLevel
	}
	version := le.Uint16(raw)
	switch version {
	case 0x100, 0x101, 0x200, 0x202:
	default:
		return l, errLevel
	}
	for i, v := range []*int{&l.Seed, &l.Variation, &l.B, &l.A, &l.C} {
		*v = int(int32(le.Uint32(raw[2+4*i:])))
	}
	rest := raw[22:]
	var fields [5]string
	kind := byte(0)
	for i := range fields {
		if i == 3 {
			if len(rest) < 1 {
				return l, errLevel
			}
			kind = rest[0]
			rest = rest[1:]
		}
		if len(rest) < 1 || int(rest[0]) >= len(rest) {
			return l, errLevel
		}
		n := int(rest[0])
		fields[i] = string(rest[1 : 1+n])
		rest = rest[1+n:]
	}
	l.Theme = strings.ToUpper(fields[3])
	l.Water = strings.ToUpper(fields[4])
	l.name = strings.TrimSuffix(name, filepath.Ext(name))
	if kind == 0 {
		l.Seed = (l.Seed &^ 1) | int(version>>8-1)
		if l.Theme == "MANHATAN" {
			l.Theme = "MANHATTAN"
		}
		return generated(l.name, l.Terrain)
	}
	if version == 0x202 {
		return l, errors.New("Eigene Höhlenkarten lassen sich online nicht übertragen.")
	}
	if kind != 1 || version != 0x101 || len(rest) != maskBytes+4 || le.Uint16(rest) != Width || le.Uint16(rest[2:]) != Height {
		return l, errLevel
	}
	l.Grafitti = newImage()
	for i, b := range rest[4:] {
		l.Grafitti[imgHeader+i] = bits.Reverse8(b)
	}
	l.wire, err = l.message(fields[0], fields[1])
	return l, err
}
