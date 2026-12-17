//go:build !windows

package library

import "os"

func publishExclusive(tmp, path string) error { return os.Link(tmp, path) }
