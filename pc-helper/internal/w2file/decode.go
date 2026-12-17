package w2file

import (
	"bytes"
	"strings"
	"unicode"
)

// cp1252 maps the bytes 0x80 to 0x9F of Windows-1252. A zero marks one of the
// five bytes the repertoire leaves undefined.
var cp1252 = [...]rune{
	0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
	0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
}

// Decode turns Windows-1252 bytes into text, as the lobby and the game use it.
func Decode(b []byte) string {
	var out strings.Builder
	out.Grow(len(b))
	for _, c := range b {
		switch {
		case c < 0x80 || c >= 0xA0:
			out.WriteRune(rune(c))
		case cp1252[c-0x80] == 0:
			out.WriteRune(0xFFFD)
		default:
			out.WriteRune(cp1252[c-0x80])
		}
	}
	return out.String()
}

// text reads a fixed-size name field up to its first NUL and removes the
// characters that would not be shown, like the reference parser does.
func text(field []byte) string {
	if i := bytes.IndexByte(field, 0); i >= 0 {
		field = field[:i]
	}
	value := Decode(field)
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7F || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, value))
}

// equalName compares a nickname from the game with a portal name. Portal
// names are unique regardless of letter case, and the game may show a
// nickname in another case than the player typed it.
func equalName(nick, name string) bool {
	if nick == "" || len(nick) != len(name) {
		return false
	}
	for i := 0; i < len(nick); i++ {
		a, b := nick[i], name[i]
		if 'A' <= a && a <= 'Z' {
			a += 'a' - 'A'
		}
		if 'A' <= b && b <= 'Z' {
			b += 'a' - 'A'
		}
		if a != b {
			return false
		}
	}
	return true
}
