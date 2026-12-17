//go:build !windows

package roundpc

import "time"

// The integrated game observer requires a Windows process identity.
func creationTime(int) time.Time { return time.Time{} }
