package roundpc

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditReplacedExecutables(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"worms2.exe", "LANDGEN.EXE"} {
		path := filepath.Join(dir, name)
		data := []byte("synthetic data, never executed")
		expected := fmt.Sprintf("%x", sha256.Sum256(data))
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := checkFile(path, expected); err != nil {
			t.Fatal(err)
		}
		data[0] ^= 1
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if checkFile(path, expected) == nil {
			t.Fatalf("accepted changed %s", name)
		}
	}
	if CheckGameFiles(dir) == nil {
		t.Fatal("accepted fake installation")
	}
}

func TestAuditMalformedRound(t *testing.T) {
	p := Profile{dir: t.TempDir()}
	if _, err := p.Launch([]byte("invalid"), []byte("invalid")); err == nil || p.started {
		t.Fatal("accepted damaged round")
	}
	entries, err := os.ReadDir(p.dir)
	if err != nil || len(entries) != 0 {
		t.Fatal("damaged input modified staging folder")
	}
	for _, value := range []string{"..", "../water", "A\\B", "name:stream", "a/b", "A\nB"} {
		if _, err := previewInputs(Terrain{Theme: "Rock", Water: value}); err == nil {
			t.Fatalf("accepted unsafe generator argument %q", value)
		}
	}
}
