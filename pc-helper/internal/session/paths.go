package session

import (
	"os"
	"path/filepath"
)

// DefaultStateDir is the shared CLI and desktop location for login and report
// state. Keep the legacy fallback name for compatibility with existing users.
func DefaultStateDir() string {
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "BnG-Pilot", "PC-Report")
	}
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, "bng-pilot-pc-report")
	}
	return ""
}
