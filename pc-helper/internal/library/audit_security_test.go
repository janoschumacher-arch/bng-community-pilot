package library

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAuditDamagedTeams(t *testing.T) {
	good := make([]byte, recordSize)
	copy(good[2:], "Ada")
	if got, err := decodeTeams(good); err != nil || len(got) != 1 || got[0].Name != "Ada" {
		t.Fatalf("control record failed: %v", err)
	}
	for _, raw := range [][]byte{good[:recordSize-1], append(bytes.Clone(good), 1), make([]byte, (maxTeams/recordSize+1)*recordSize)} {
		if teams, err := decodeTeams(raw); err == nil || len(teams) > 0 {
			t.Fatalf("accepted malformed record length %d", len(raw))
		}
	}
	for _, index := range []int{2, 68, 104} {
		bad := bytes.Clone(good)
		bad[index] = '\n'
		if teams, err := decodeTeams(append(bytes.Clone(good), bad...)); err == nil || len(teams) > 0 {
			t.Fatalf("accepted partial team list with control byte at %d", index)
		}
	}
}

func TestAuditMapDamageAndNames(t *testing.T) {
	level := Level{Name: "Map1", Theme: "GULF", Water: "RED", Mask: base64.StdEncoding.EncodeToString(append(make([]byte, maskBytes/2), bytes.Repeat([]byte{255}, maskBytes/2)...))}
	raw, err := pack(level)
	if err != nil {
		t.Fatal(err)
	}
	p := profile{root: t.TempDir()}
	p.view.Themes = []string{level.Theme}
	p.view.Waters = []string{level.Water}
	path := filepath.Join(p.root, "Map1.lev")
	inspect := func(data []byte) string {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		_, problem := p.inspectMap(path)
		return problem
	}
	if reason := inspect(raw); reason != "" {
		t.Fatal(reason)
	}
	broken := bytes.Clone(raw)
	broken[0] ^= 255
	for i, bad := range [][]byte{broken, raw[:len(raw)/2], make([]byte, 1<<20+1)} {
		if inspect(bad) == "" {
			t.Fatalf("accepted corrupt level %d", i)
		}
	}
	invalid := []string{"../map", "..\\map", "Map:stream", "C:\\map", "file/other", "Foo\x00Z", "Foo\nBar", "\\\\folder\\map"}
	if runtime.GOOS == "windows" {
		invalid = append(invalid, "CoN", "LPT1", "NUL.txt", "COM1", "AUX .old", "prn.v2")
	}
	for _, name := range invalid {
		level.Name = name
		if data, err := pack(level); !errors.Is(err, errMapName) || len(data) != 0 {
			t.Fatalf("accepted invalid map name %q", name)
		}
	}
}
