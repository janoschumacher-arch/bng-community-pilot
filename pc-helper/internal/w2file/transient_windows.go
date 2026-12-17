//go:build windows

package w2file

import (
	"errors"
	"syscall"
)

// Windows reports a file held by its writer with one of these errors.
func isSharingViolation(err error) bool {
	return errors.Is(err, syscall.Errno(32)) || // ERROR_SHARING_VIOLATION
		errors.Is(err, syscall.Errno(33)) // ERROR_LOCK_VIOLATION
}
