package dptransport

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Exercise the pipe parser without starting DirectPlay or a relay.
func TestAuditHelperFrames(t *testing.T) {
	packet := func(kind, id, n uint32, data []byte) []byte {
		le := binary.LittleEndian
		b := le.AppendUint32(nil, kind)
		b = le.AppendUint32(b, id)
		return append(le.AppendUint32(b, n), data...)
	}
	invalid := []struct {
		label string
		raw   []byte
		want  error
	}{
		{"header", []byte{1}, errConnection},
		{"short", packet(message, 1, 2, []byte{7}), errConnection},
		{"huge", packet(message, 1, ^uint32(0), nil), errProtocol},
		{"empty", packet(message, 1, 0, nil), errProtocol},
		{"unknown", packet(99, 1, 0, nil), errProtocol},
		{"flags", packet(opened, 1, 1, []byte{255}), errProtocol},
		{"zeroID", packet(opened, 0, 0, nil), errProtocol},
		{"sender", packet(namedMessage, ^uint32(0), nameBytes+1, nil), errProtocol},
		{"ack", packet(sent, 1, 1, nil), errProtocol},
		{"shutdown", packet(groupClosed, 1, 7, nil), errProtocol},
		{"unterminated", packet(namedMessage, 1, nameBytes+1, bytes.Repeat([]byte{'x'}, nameBytes+1)), errProtocol},
		{"padding", packet(namedMessage, 1, nameBytes+1, append([]byte{'A', 0, 'B'}, make([]byte, nameBytes-2)...)), errProtocol},
	}
	for _, tc := range invalid {
		t.Run(tc.label, func(t *testing.T) {
			got := readFrame(bytes.NewReader(tc.raw))
			if !errors.Is(got.err, tc.want) || len(got.data) != 0 || got.name != "" {
				t.Fatalf("invalid frame returned content or wrong error: %v", got.err)
			}
		})
	}
	payload := bytes.Repeat([]byte{7}, maxMessage)
	body := append(make([]byte, nameBytes), payload...)
	copy(body, "Ada")
	pipe := bytes.NewReader(append(packet(namedMessage, 7, uint32(len(body)), body), packet(sent, 7, 0, nil)...))
	if got := readFrame(pipe); got.err != nil || got.name != "Ada" || got.id != 7 || !bytes.Equal(got.data, payload) {
		t.Fatal("valid maximum frame rejected")
	}
	if next := readFrame(pipe); next.err != nil || next.kind != sent || pipe.Len() != 0 {
		t.Fatal("next frame misaligned")
	}
}

func TestAuditRelayStatus(t *testing.T) {
	guest := newStatus(false)
	guest.Write(bytes.Repeat([]byte{'x'}, 1<<16))
	if len(guest.line) > 4096 {
		t.Fatal("unbounded diagnostic line")
	}
	guest.Write([]byte("\n[Info] CreateRoom: Response received, result: 1\n[Info] JoinRoom: Response received, result: 0\n"))
	if guest.ready || len(guest.status) != 0 {
		t.Fatal("guest incorrectly marked ready")
	}
	guest.Write([]byte("[Info] JoinRoom: Response rece"))
	guest.Write([]byte("ived, result: 1\r\n"))
	if !guest.ready || len(guest.status) != 1 || <-guest.status != nil {
		t.Fatal("valid acknowledgement ignored")
	}
	guest.Write([]byte("Connection closed by peer\n"))
	if len(guest.status) != 1 || !errors.Is(<-guest.status, errRelay) {
		t.Fatal("disconnection ignored")
	}
}

func TestAuditReplacedProvider(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows provider")
	}
	root := t.TempDir()
	for _, n := range []int{131071, 131072, 131073} {
		if err := os.WriteFile(filepath.Join(root, providerName), make([]byte, n), 0600); err != nil {
			t.Fatal(err)
		}
		if data, err := prepareProvider(root, 0); !errors.Is(err, errInstall) || data != nil {
			t.Fatalf("unexpected provider accepted at %d bytes", n)
		}
	}
}
