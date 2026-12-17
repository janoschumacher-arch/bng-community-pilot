package lobby

import (
	"bytes"
	"testing"
)

func FuzzAuditLobbyPacket(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0x58, 2, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{0x58, 2, 0, 0, 0x60, 0, 0, 0, 0xff, 0xff, 0xff, 0x7f})
	f.Add([]byte{0x58, 2, 0, 0, 0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 65536 {
			return
		}
		packet, err := readPacket(bytes.NewReader(data))
		if err == nil && (len(packet.data) > 3*maxPayload || len(packet.name) > 3*nameBytes) {
			t.Fatal("decoded packet exceeds field limits")
		}
	})
}
