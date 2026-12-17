package pregame

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"strings"

	"bngpilot/pc-helper/internal/w2file"
)

var (
	errFreeOnly        = errors.New("Zwei Teams je Spieler sind nur im freien Spiel verfügbar.")
	errFourSize        = errors.New("Bei vier Teams sind höchstens vier Würmer pro Team möglich.")
	errMismatch        = errors.New("Karte oder Spieldaten der vier Teams stimmen nicht überein. Die Runde wurde nicht gestartet.")
	errMultiPlayerName = errors.New("Für vier Teams brauchen beide Spieler Namen ohne unsichtbare Zeichen oder Leerzeichen am Rand.")
	errMultiTeamName   = errors.New("Wähle ein Team ohne unsichtbare Zeichen oder Leerzeichen am Namensrand. Du kannst den Namen unter Teams & Karten ändern.")
)

func (s *Session) perPlayer() int {
	if s.cfg.MultiTeam {
		return 2
	}
	return 1
}

func (s *Session) owned(id uint32) int {
	n := 0
	for _, t := range s.teams {
		if t.owner == id {
			n++
		}
	}
	return n
}

// Keep the original indices, even if an imported team cannot be used in
// a four-team round. Two other valid choices are sufficient.
func checkMultiTeams(list []team) error {
	var first string
	var invalid bool
	for _, t := range list {
		if !w2file.ValidFreeName(t.name) {
			invalid = true
		} else if first == "" {
			first = t.name
		} else if !strings.EqualFold(first, t.name) {
			return nil
		}
	}
	if invalid {
		return errMultiTeamName
	}
	return errors.New("Für diese Partie brauchst du zwei unterschiedlich benannte Teams. Lege sie unter Teams & Karten an.")
}

func (s *Session) incomingTeam(data []byte) (team, error) {
	t, err := decodeTeam(data)
	if err == nil && s.cfg.MultiTeam && !w2file.ValidFreeName(t.name) {
		return team{}, errMultiTeamName
	}
	return t, err
}

func (s *Session) teamNamed(name string) *team {
	for i := range s.teams {
		if strings.EqualFold(s.teams[i].name, name) {
			return &s.teams[i]
		}
	}
	return nil
}

// Four-team v1 runs under a separate DirectPlay application. Both players
// must produce the same shuffled records, rules and generated landscape
// before the handoff. The host-address field and local player number are
// machine-specific. Negotiated team editing uses the same check. The
// original two-team protocol has no additional bytes.
func (s *Session) checkedMessage(msg []byte) []byte {
	if !s.cfg.MultiTeam && s.edit.key == 0 {
		return msg
	}
	g := s.prepared.Game
	h := sha256.New()
	h.Write(g[:286])
	h.Write(g[335:3164])
	h.Write(g[3165:])
	h.Write(s.prepared.Land)
	return h.Sum(msg)
}

func (s *Session) verifyMessage(data []byte, header int) error {
	if !s.cfg.MultiTeam && s.edit.key == 0 {
		if len(data) != header {
			return errPacket
		}
		return nil
	}
	if len(data) != header+sha256.Size || !bytes.Equal(data[header:], s.checkedMessage(nil)) {
		if !s.cfg.MultiTeam {
			return errors.New("Karte oder Spieldaten stimmen nach der Teamwahl nicht überein.")
		}
		return errMismatch
	}
	return nil
}

func (s *Session) acceptExtraTeam(t team) error {
	if old := s.teamNamed(t.name); old != nil {
		if *old == t {
			return nil
		}
		return errRoster
	}
	if s.guest.id == 0 || s.owned(t.owner) >= s.perPlayer() {
		return errRoster
	}
	if t.owner == s.cfg.ID {
		if s.requested == nil || *s.requested != t {
			return errRoster
		}
		s.requested = nil
	} else if t.owner != s.host.id {
		return errRoster
	}
	s.teams = append(s.teams, t)
	return nil
}
