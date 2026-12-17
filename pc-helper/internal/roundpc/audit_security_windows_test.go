package roundpc

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"bngpilot/pc-helper/internal/gamepath"
)

// Exercise a real Windows reparse point without administrator symlink rights.
// Both ends are temporary and entirely under this test's control.
func TestAuditJunction(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	child := filepath.Join(target, "child")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	if !gamepath.IsLocal(child) || !PreviewDirectory(child) {
		t.Fatalf("ordinary local folder rejected: local %v preview %v", gamepath.IsLocal(child), PreviewDirectory(child))
	}
	link := filepath.Join(root, "junction")
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe"), "-NonInteractive", "-NoProfile", "-Command", "New-Item -ItemType Junction -Path $env:AUDIT_LINK -Target $env:AUDIT_TARGET -ErrorAction Stop | Out-Null")
	cmd.Env = append(os.Environ(), "AUDIT_LINK="+link, "AUDIT_TARGET="+target)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create temporary junction: %v %s", err, out)
	}
	if resolved, err := filepath.EvalSymlinks(link); err != nil || resolved != target {
		t.Fatalf("junction not installed: %v", err)
	}
	for _, dir := range []string{link, filepath.Join(link, "child")} {
		if gamepath.IsLocal(dir) || PreviewDirectory(dir) {
			t.Fatal("accepted a directory at or below a junction")
		}
	}
}

func TestAuditStagedProviderReplacement(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"dpwsockx.dll", "Worm2NAT.ini"} {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, 131072), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if checkNetworkFiles(dir) == nil {
		t.Fatal("same-size replacement DLL accepted for game launch")
	}
}
