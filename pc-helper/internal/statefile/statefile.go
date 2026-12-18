// Package statefile handles short sharing conflicts on local state files.
// Retry only a single filesystem operation, never a full save or request.
package statefile

import "os"

// Replace publishes an already closed temporary file without deleting
// the previous state first. The caller serializes writes to this path.
func Replace(temporary, destination string) error {
	return ReplaceChecked(temporary, destination, nil)
}

// ReplaceChecked validates the caller's preconditions before each rename.
// A failed check stops the operation, even for a transient filesystem error.
func ReplaceChecked(temporary, destination string, check func() error) error {
	return retry(destination, check, func() error { return os.Rename(temporary, destination) })
}

// Remove clears a state file. Missing-file handling is up to the caller.
func Remove(path string) error {
	return RemoveChecked(path, nil)
}

// RemoveChecked revalidates the state before each attempt to remove a file.
func RemoveChecked(path string, check func() error) error {
	return retry(path, check, func() error { return os.Remove(path) })
}
