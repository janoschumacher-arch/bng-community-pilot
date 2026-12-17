//go:build !windows

package w2file

func isSharingViolation(error) bool { return false }
