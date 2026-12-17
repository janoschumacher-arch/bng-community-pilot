package dptransport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt in only for a helper just built from reviewed sources. No DLLs or
// provider settings are staged. main.c must exit before COM initialization.
func TestAuditNativeRejectsInvalidConfig(t *testing.T) {
	digest := os.Getenv("BNG_AUDIT_HELPER_SHA256")
	if digest == "" {
		t.Skip("set BNG_AUDIT_HELPER_SHA256 to the trusted, locally built helper digest")
	}
	image, err := executable.ReadFile("helper/" + helperName)
	if err != nil || !strings.EqualFold(fmt.Sprintf("%x", sha256.Sum256(image)), digest) {
		t.Fatal("embedded helper missing or hash mismatch")
	}
	root := t.TempDir()
	path := filepath.Join(root, helperName)
	if err := os.WriteFile(path, image, 0700); err != nil {
		t.Fatal(err)
	}
	flags := make([]byte, 52)
	flags[0], flags[1], flags[18] = 0x80, 'A', 'B'
	unterminated := bytes.Clone(flags)
	unterminated[0], unterminated[17] = 0, 'X'
	for label, data := range map[string][]byte{
		"empty": nil, "short": make([]byte, 51), "noNames": make([]byte, 52),
		"unknownFlag": flags, "unterminated": unterminated,
	} {
		t.Run(label, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, path)
			cmd.Dir = root
			cmd.Stdin = bytes.NewReader(data)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 2 || len(out) != 0 {
				t.Fatalf("expected silent config rejection, got %v and %d output bytes", err, len(out))
			}
		})
	}
}
