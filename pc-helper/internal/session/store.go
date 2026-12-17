// Package session stores the PC helper's portal session independently of any
// user interface. The access code is never part of a session.
package session

import (
	"encoding/json"
	"errors"
	"fmt"

	"bngpilot/pc-helper/internal/secure"
)

// ErrUnreadable marks damaged, malformed or otherwise unreadable stored data.
var ErrUnreadable = errors.New("die gespeicherte Anmeldung ist nicht lesbar")

// ErrInvalid marks a session that is incomplete and must not be saved.
var ErrInvalid = errors.New("die Anmeldung ist unvollständig")

// Session is the JSON format already used by the CLI in session.bin. Token is
// deliberately confined to this internal package's consumers and must never be
// copied into a UI DTO.
type Session struct {
	Portal string `json:"portal"`
	Player string `json:"player"`
	Token  string `json:"token"`
}

// Store persists sessions through the platform's secure keeper.
type Store struct {
	keeper secure.Keeper
}

// New creates a session store. The caller chooses the platform keeper.
func New(keeper secure.Keeper) *Store { return &Store{keeper: keeper} }

// Protection describes how the underlying keeper protects the token.
func (s *Store) Protection() string {
	if s == nil || s.keeper == nil {
		return ""
	}
	return s.keeper.Kind()
}

// Load returns nil without an error when no session is stored. Malformed JSON,
// missing required fields and keeper failures are reported as ErrUnreadable.
func (s *Store) Load() (*Session, error) {
	if s == nil || s.keeper == nil {
		return nil, fmt.Errorf("%w: kein Speicher konfiguriert", ErrUnreadable)
	}
	raw, err := s.keeper.Load()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var stored Session
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, fmt.Errorf("%w: ungültiges JSON", ErrUnreadable)
	}
	if !valid(stored) {
		return nil, fmt.Errorf("%w: unvollständige Daten", ErrUnreadable)
	}
	return &stored, nil
}

// Save protects and atomically stores a complete session through the keeper.
func (s *Store) Save(stored Session) error {
	if s == nil || s.keeper == nil {
		return errors.New("kein Speicher für die Anmeldung konfiguriert")
	}
	if !valid(stored) {
		return ErrInvalid
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		return errors.New("die Anmeldung konnte nicht kodiert werden")
	}
	if err := s.keeper.Save(raw); err != nil {
		return fmt.Errorf("die Anmeldung konnte nicht geschützt gespeichert werden: %w", err)
	}
	return nil
}

// Clear removes the stored session. Clearing an absent session succeeds.
func (s *Store) Clear() error {
	if s == nil || s.keeper == nil {
		return errors.New("kein Speicher für die Anmeldung konfiguriert")
	}
	return s.keeper.Clear()
}

func valid(stored Session) bool {
	return stored.Portal != "" && stored.Player != "" && stored.Token != ""
}
