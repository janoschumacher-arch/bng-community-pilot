package lobby

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"testing/iotest"
)

func TestWindows1252(t *testing.T) {
	for i := 32; i < 256; i++ {
		c := decode([]byte{byte(i), 0, 65})
		b, ok := encode(c)
		switch i {
		case 127, 129, 141, 143, 144, 157:
			if ok {
				t.Errorf("unzulässiges Zeichen %x", i)
			}
		default:
			if !ok || len(b) != 1 || b[0] != byte(i) {
				t.Errorf("Zeichen %x → %q → %x", i, c, b)
			}
		}
	}
	if b, ok := encode("€‚ŒŽŸÄß"); !ok || !bytes.Equal(b, []byte{0x80, 0x82, 0x8c, 0x8e, 0x9f, 0xc4, 0xdf}) {
		t.Errorf("Windows-1252: %x", b)
	}
	if !validName(strings.Repeat("€", 19)) || validName(strings.Repeat("ü", 20)) ||
		!validChat(strings.Repeat("ü", 200)) || validChat(strings.Repeat(" ü", 101)) {
		t.Fatal("falsche Zeichengrenze")
	}
	for _, invalid := range []string{"", "A\nB", "a\x00b", "😸", "Ж", "\ufffd", "X\x7fY"} {
		if validName(invalid) || validChat(invalid) {
			t.Errorf("ungültige Eingabe akzeptiert: %q", invalid)
		}
	}
}

func TestPacketFraming(t *testing.T) {
	msg := named(createGame, "Dorf – BnG", "Jörg", 73, true, 0)
	if len(msg) != 99 || binary.LittleEndian.Uint32(msg[4:]) != 0x376 ||
		binary.LittleEndian.Uint32(msg[12:]) != 73 || binary.LittleEndian.Uint32(msg[16:]) != 0x800 ||
		!bytes.Equal(msg[24:29], []byte{'J', 0xf6, 'r', 'g', 0}) ||
		!bytes.Equal(msg[49:63], []byte{0x17, 0x17, 0x17, 0x17, 1, 1, 1, 2, 0, 49, 49, 4, 2, 1}) {
		t.Fatalf("Ankündigung: %x", msg)
	}
	p, err := readPacket(iotest.OneByteReader(bytes.NewReader(msg)))
	must(t, err)
	if p.code != createGame || p.name != "Dorf – BnG" || p.data != "Jörg" || p.access != 2 {
		t.Fatalf("Paket: %+v", p)
	}
	b := words(1000, 0x7ff, 10, 11, 12, 13, 14, 20, 3)
	b = append(b, 'D', 'A', 0)
	b = append(b, words(7)...)
	b = append(b, msg[29:]...)
	p, err = readPacket(bytes.NewReader(b))
	must(t, err)
	if p.value0 != 10 || p.value1 != 11 || p.value3 != 13 || p.name != "Dorf – BnG" || p.data != "DA" || p.failure != 7 || p.access != 2 {
		t.Fatalf("Feldreihenfolge: %+v", p)
	}
	for i := 0; i < len(b); i++ {
		if _, err := readPacket(bytes.NewReader(b[:i])); err == nil {
			t.Fatalf("abgeschnittenes Paket (%d) akzeptiert", i)
		}
	}
	for _, bad := range [][]byte{words(600, 0x800), words(600, -1), words(600, 0x20), words(600, 0x40), words(600, 0x60, -1), words(600, 0x60, 4097)} {
		if _, err := readPacket(bytes.NewReader(bad)); !errors.Is(err, errProtocol) {
			t.Errorf("ungültiges Paket: %x führt zu %v", bad, err)
		}
	}
}

func TestChatScopeAndBound(t *testing.T) {
	s := session{state: Snapshot{RoomID: 73}, userID: 7}
	chatPacket := packet{code: chat, value0: 9, value3: 73, data: "GRP:[ Jörg ]  Nachricht"}
	for _, bad := range []packet{
		{code: chat, value0: 9, value3: 74, data: chatPacket.data},
		{code: chat, value0: 7, value3: 73, data: chatPacket.data},
		{code: chat, value0: 9, value3: 73, data: "GRP:[ Andere ]  zwei\nZeilen"},
		{code: chat, value0: 9, value3: 73, data: "GRP:[  ]  anonym"},
		{code: chat, value0: 9, value3: 73, data: "privat"},
	} {
		if s.notify(bad) {
			t.Fatal("fremde oder nicht darstellbare Nachricht")
		}
	}
	for i := 0; i < maxChatLines+2; i++ {
		if !s.notify(chatPacket) || s.state.ChatReceived != uint64(i+1) {
			t.Fatalf("Empfangszähler nach Nachricht %d: %d", i+1, s.state.ChatReceived)
		}
	}
	if len(s.state.Chat) != 50 || s.state.Chat[0].Sender != "Jörg" || s.state.Chat[0].Text != "Nachricht" {
		t.Fatal("Chatgrenze oder Absender")
	}
}

func TestInvalidInputDoesNotDial(t *testing.T) {
	ctx := context.Background()
	c := New(Options{DialContext: func(context.Context, string, string) (net.Conn, error) {
		t.Error("unerwartete Verbindung")
		return nil, io.EOF
	}})
	defer c.Close()
	for _, v := range [][3]string{{"", "A", ""}, {"127.0.0.1", "Nick", ""}, {FragNet, "", ""}, {FragNet, "F🐛", ""}, {Networks333, "x", "r\nm"}} {
		if err := c.Connect(ctx, v[0], v[1], v[2]); err == nil {
			t.Fatal("Anmeldung mit ungültigen Daten")
		}
	}
	if err := c.Refresh(ctx); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("Aktualisierung ohne Verbindung: %v", err)
	}
	c.Close()
	if err := c.Connect(ctx, FragNet, "Jano"); !errors.Is(err, ErrClosed) {
		t.Fatalf("Anmeldung nach Close: %v", err)
	}
	if address(FragNet) != "master.frag-net.com:17000" || address(Networks333) != "worms2.333networks.com:17000" {
		t.Fatal("falsche Server")
	}
}

func FuzzReadPacket(f *testing.F) {
	for _, packet := range [][]byte{
		named(login, "Jörg", "", 0, false, 0),
		named(createGame, "Gastspiel", "Jörg", 73, true, 47),
		messagePacket(17, 73, "Gast", "Hallo"),
		words(351, 0), words(600, 0x60, -1),
	} {
		f.Add(packet)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		r := bytes.NewReader(b)
		_, err := readPacket(r)
		if err == nil && len(b)-r.Len() > 8+6*4+4+maxPayload+4+nameBytes+sessionBytes {
			t.Fatal("Paketgrenze überschritten")
		}
	})
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
