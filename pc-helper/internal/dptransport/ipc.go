package dptransport

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"

	"bngpilot/pc-helper/internal/w2file"
)

const (
	opened       = 1
	message      = 2
	sent         = 3
	failure      = 4
	namedMessage = 5
	groupClosed  = 6
	nameBytes    = 17
	maxMessage   = 65536
)

var (
	errProtocol           = errors.New("Der DirectPlay-Helfer hat ungültige Daten geliefert.")
	errRelay              = errors.New("Das Worm2NAT-Relay hat die Verbindung beendet oder die Anmeldung abgelehnt.")
	errConnection         = errors.New("Die DirectPlay-Verbindung wurde unterbrochen. Prüfe DirectPlay und die lokale Installation.")
	errTimeout            = errors.New("Die DirectPlay-Vorbereitung antwortet nicht. Bitte erneut verbinden.")
	errClosed             = errors.New("Die DirectPlay-Vorbereitung ist beendet.")
	errHandoff            = errors.New("Bitte die Gruppenpartie erneut vorbereiten.")
	errHandoffInterrupted = fmt.Errorf("Die Spielvorbereitung wurde vor der Übergabe unterbrochen. %w", errHandoff)
	errHandoffTimeout     = fmt.Errorf("Das Beenden der Spielvorbereitung dauerte zu lange. %w", errHandoff)
	errHandoffMissing     = fmt.Errorf("Der DirectPlay-Helfer hat seine Abmeldung nicht bestätigt. %w", errHandoff)
	errHandoffPlayer      = fmt.Errorf("DirectPlay konnte den lokalen Spieler nicht abmelden. %w", errHandoff)
	errHandoffSession     = fmt.Errorf("DirectPlay konnte die Vorbereitungssitzung nicht schließen. %w", errHandoff)
	errHandoffRecord      = fmt.Errorf("Die Abschlussmeldung des DirectPlay-Helfers ist ungültig. %w", errHandoff)
	errHandoffExit        = fmt.Errorf("Der DirectPlay-Helfer hat sich mit einem Fehler beendet. %w", errHandoff)
	errPassword           = errors.New("Das Spielpasswort ist falsch.")
	errProtection         = errors.New("Der Passwortschutz der Partie hat sich geändert. Wähle die Partie erneut.")
	errNoSession          = errors.New("Die angebotene Partie ist nicht mehr erreichbar.")
)

type frame struct {
	kind, id uint32
	data     []byte
	name     string
	err      error
	eof      bool
}

func readFrame(r io.Reader) frame {
	var header [12]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return frame{err: errConnection, eof: err == io.EOF}
	}
	f := frame{kind: binary.LittleEndian.Uint32(header[:]), id: binary.LittleEndian.Uint32(header[4:])}
	n := binary.LittleEndian.Uint32(header[8:])
	switch f.kind {
	case opened:
		if f.id == 0 || n > 1 {
			return frame{err: errProtocol}
		}
	case message:
		if n == 0 || n > maxMessage {
			return frame{err: errProtocol}
		}
	case namedMessage:
		if f.id == 0 || f.id == ^uint32(0) || n <= nameBytes || n > nameBytes+maxMessage {
			return frame{err: errProtocol}
		}
	case sent, failure:
		if n != 0 {
			return frame{err: errProtocol}
		}
	case groupClosed:
		if f.id == 0 || f.id == ^uint32(0) || n != 8 {
			return frame{err: errProtocol}
		}
	default:
		return frame{err: errProtocol}
	}
	if n > 0 {
		f.data = make([]byte, n)
		if _, err := io.ReadFull(r, f.data); err != nil {
			return frame{err: errConnection}
		}
		if f.kind == opened && f.data[0] != teamEditFlag && f.data[0] != trioFlag && groupSize(f.data[0]) == 0 {
			return frame{err: errProtocol}
		}
		if f.kind == namedMessage {
			name := f.data[:nameBytes]
			end := bytes.IndexByte(name, 0)
			if end < 1 {
				return frame{err: errProtocol}
			}
			f.name = w2file.Decode(name[:end])
			var canonical [nameBytes]byte
			if strings.TrimSpace(f.name) != f.name || strings.ContainsAny(f.name, "'\"") ||
				!encodeField(canonical[:], f.name) || !bytes.Equal(canonical[:], name) {
				return frame{err: errProtocol}
			}
			f.data = f.data[nameBytes:]
		}
	}
	if f.kind == failure {
		switch f.id {
		case 0x88770154:
			f.err = errPassword
		case 0x8877000a:
			f.err = errProtection
		case 0x887700dc, 0x887700fa:
			f.err = errNoSession
		default:
			f.err = fmt.Errorf("DirectPlay meldet Fehler %08X.", f.id)
		}
	}
	return f
}

// The installed provider reports CreateRoom asynchronously, even after
// DirectPlay has assigned a player ID. Only signal readiness on its positive
// acknowledgement. Discard all other diagnostic text without logging it.
type relayStatus struct {
	line     []byte
	expected []byte
	status   chan error
	ready    bool
}

func newStatus(host bool) *relayStatus {
	action := "JoinRoom"
	if host {
		action = "CreateRoom"
	}
	return &relayStatus{expected: []byte("[Info] " + action + ": Response received, result: 1"), status: make(chan error, 2)}
}
func (s *relayStatus) Write(data []byte) (int, error) {
	for _, c := range data {
		if c != '\n' {
			if len(s.line) < 4096 {
				s.line = append(s.line, c)
			}
			continue
		}
		line := bytes.TrimSpace(s.line)
		if !s.ready && bytes.HasSuffix(line, s.expected) {
			s.ready = true
			select {
			case s.status <- nil:
			default:
			}
		} else if bytes.Contains(line, []byte("Connection closed by peer")) ||
			bytes.Contains(line, []byte("Failed to connect to the Relay")) ||
			bytes.Contains(line, []byte("Failed to create room")) ||
			bytes.Contains(line, []byte("Failed to join room")) ||
			bytes.Contains(line, []byte("socket closed")) {
			select {
			case s.status <- errRelay:
			default:
			}
		}
		clear(s.line)
		s.line = s.line[:0]
	}
	return len(data), nil
}
