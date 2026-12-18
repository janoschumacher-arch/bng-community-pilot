// Package secure stores the session token of the helper so that neither the
// access code nor the token needs to be typed or shown again.
package secure

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"bngpilot/pc-helper/internal/statefile"
)

var errUnreadable = errors.New("der gespeicherte Sitzungstoken ist nicht lesbar")

// Keeper keeps a small secret for this user.
type Keeper interface {
	// Load returns the stored secret, or nil and no error when nothing is stored.
	Load() ([]byte, error)
	Save(data []byte) error
	Clear() error
	// Kind names the protection for the player.
	Kind() string
}

// protector turns a secret into bytes that may rest on disk, and back.
type protector interface {
	Protect([]byte) ([]byte, error)
	Unprotect([]byte) ([]byte, error)
}

// magic tells a session file of this program from anything else.
var magic = []byte("BNGPSESSION1")

// fileKeeper stores a protected secret in one private file.
type fileKeeper struct {
	path      string
	protector protector
	kind      string
}

func (k *fileKeeper) Kind() string { return k.kind }

func (k *fileKeeper) Load() ([]byte, error) {
	raw, err := os.ReadFile(k.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(raw, magic) {
		return nil, errUnreadable
	}
	secret, err := k.protector.Unprotect(raw[len(magic):])
	if err != nil {
		return nil, errUnreadable
	}
	return secret, nil
}

func (k *fileKeeper) Save(data []byte) error {
	protected, err := k.protector.Protect(data)
	if err != nil {
		return err
	}
	content := append(append([]byte(nil), magic...), protected...)
	if err := os.MkdirAll(filepath.Dir(k.path), 0o700); err != nil {
		return err
	}
	temporary := k.path + ".tmp"
	if err := os.WriteFile(temporary, content, 0o600); err != nil {
		return err
	}
	if err := statefile.Replace(temporary, k.path); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

func (k *fileKeeper) Clear() error {
	err := statefile.Remove(k.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("der gespeicherte Sitzungstoken konnte nicht entfernt werden: %w", err)
	}
	return nil
}
