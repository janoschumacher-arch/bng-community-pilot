//go:build windows

package secure

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditDPAPIStorageTamperAndClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.bin")
	keeper := NewKeeper(path)
	secret := []byte("AUDIT-SYNTHETIC-BEARER-DO-NOT-USE-FOR-LOGIN")
	if err := keeper.Save(secret); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, secret) {
		t.Fatal("plaintext token stored on disk")
	}
	loaded, err := keeper.Load()
	if err != nil || !bytes.Equal(loaded, secret) {
		t.Fatal("same-user encrypted token roundtrip failed")
	}
	raw[len(raw)-1] ^= 0x80
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := keeper.Load(); err == nil {
		t.Fatal("tampered encrypted token accepted")
	}
	if err := keeper.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("clear did not remove token file")
	}
	if err := keeper.Clear(); err != nil {
		t.Fatal("clearing an absent session must be safe")
	}
}
