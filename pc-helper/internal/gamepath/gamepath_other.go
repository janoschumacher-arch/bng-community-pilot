//go:build !windows

package gamepath

import (
	"os"
	"path/filepath"
	"strings"
)

// Native discovery is Windows-only. Other builds can still validate local
// test folders supplied by the caller.
func Candidates() []string { return nil }
func IsLocal(path string) bool {
	if !filepath.IsAbs(path) || strings.HasPrefix(path, "//") {
		return false
	}
	for path = filepath.Clean(path); path != filepath.Dir(path); path = filepath.Dir(path) {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}
