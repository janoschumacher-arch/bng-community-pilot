package runtimecfg_test

import (
	"os"
	"path/filepath"
	"testing"

	"bngpilot/pc-helper/internal/runtimecfg"
)

func TestConfigRoundTripAndDamageProtection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "desktop.json")
	want := runtimecfg.Config{WrapperPath: filepath.Join(t.TempDir(), "wrapper.cmd"), GameFolder: filepath.Join(t.TempDir(), "game")}
	if err := runtimecfg.Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := runtimecfg.Load(path)
	if err != nil || got != want {
		t.Fatalf("Roundtrip = %+v, %v", got, err)
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"wrapperPath":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runtimecfg.Load(path); err == nil {
		t.Fatal("beschädigte Konfiguration wurde akzeptiert")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != `{"version":1,"wrapperPath":` {
		t.Fatal("beschädigte Konfiguration wurde ersetzt")
	}
}

func TestWrapperRulesRejectDirectGameAndRelativePath(t *testing.T) {
	if err := runtimecfg.ValidateWrapper("wrapper.cmd"); err == nil {
		t.Fatal("relativer Wrapper wurde akzeptiert")
	}
	direct := filepath.Join(t.TempDir(), "worms2.exe")
	if err := os.WriteFile(direct, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runtimecfg.ValidateWrapper(direct); err == nil {
		t.Fatal("direkter Spielstart wurde akzeptiert")
	}
}
