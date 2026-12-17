package library

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"strings"

	"bngpilot/pc-helper/internal/pregame"
	"bngpilot/pc-helper/internal/w2file"
)

const recordSize = 412

type Team struct {
	Index    int      `json:"index"`
	Name     string   `json:"name"`
	Speech   string   `json:"speech"`
	Worms    []string `json:"worms"`
	Strength int      `json:"strength"`
	Revision string   `json:"revision"`
}

func label(field []byte) string {
	if index := bytes.IndexByte(field, 0); index >= 0 {
		field = field[:index]
	}
	return strings.ReplaceAll(w2file.Decode(field), "\uFFFD", "?")
}

func decodeTeams(raw []byte) ([]Team, error) {
	if len(raw)%recordSize != 0 || len(raw) > maxTeams {
		return nil, errors.New("Die Teamdatei ist beschädigt.")
	}
	teams := []Team{}
	for i := 0; i < len(raw); i += recordSize {
		r := raw[i : i+recordSize]
		t := Team{Index: i / recordSize, Name: label(r[2:18]), Speech: label(r[68:102]),
			Strength: int(binary.LittleEndian.Uint32(r[384:]))}
		if t.Name == "" {
			continue
		}
		// A full-sized record may still contain names the network cannot
		// represent. Match pregame.savedTeam and team.message, including
		// support for empty worm names in older local team files.
		if _, err := pregame.EncodeLabel(t.Name, 17); err != nil || strings.TrimSpace(t.Name) == "" {
			return nil, errors.New("Ungültiger Teamname in der Teamdatei.")
		}
		if _, err := pregame.EncodeLabel(t.Speech, 35); err != nil {
			return nil, errors.New("Ungültige Stimme in der Teamdatei.")
		}
		for j := 0; j < 8; j++ {
			name := label(r[104+20*j : 120+20*j])
			if _, err := pregame.EncodeLabel(name, 17); err != nil {
				return nil, errors.New("Ungültiger Wurmname in der Teamdatei.")
			}
			t.Worms = append(t.Worms, name)
		}
		teams = append(teams, t)
	}
	return teams, nil
}

func putLabel(dst []byte, value string, width int) error {
	field, err := pregame.EncodeLabel(value, width)
	if err != nil {
		return err
	}
	clear(dst)
	copy(dst, field)
	return nil
}

func (p *profile) editTeam(t Team, action string) ([]byte, error) {
	if t.Revision != p.view.Revision {
		return nil, errConflict
	}
	if p.view.TeamProblem != "" && action != "undo" && action != "reset" {
		return nil, errors.New(p.view.TeamProblem)
	}
	data := bytes.Clone(p.teams.active().raw)
	current := slices.IndexFunc(p.view.Teams, func(item Team) bool { return item.Index == t.Index })
	switch action {
	case "undo":
		if !p.view.Backup {
			return nil, errConflict
		}
		return p.teams.backup.raw, nil
	case "reset":
		if !p.view.CanReset {
			return nil, errConflict
		}
		return p.teams.original.raw, nil
	case "delete":
		if current < 0 {
			return nil, errConflict
		}
		start := t.Index * recordSize
		return slices.Delete(data, start, start+recordSize), nil
	case "new":
		if len(data)+recordSize > maxTeams {
			return nil, errors.New("Die Teamliste ist voll.")
		}
		t.Index = len(data) / recordSize
		current = -1
		data = append(data, make([]byte, recordSize)...)
	case "save":
		if current < 0 {
			return nil, errConflict
		}
	default:
		return nil, errConflict
	}
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" || len(t.Worms) != 8 || t.Strength < 0 || t.Strength > 100 {
		return nil, errors.New("Bitte Teamname, acht Wurmnamen und gültige Spielstärke prüfen.")
	}
	for _, other := range p.view.Teams {
		if other.Index != t.Index && strings.EqualFold(t.Name, other.Name) {
			return nil, errors.New("Diesen Teamnamen gibt es bereits.")
		}
	}
	if t.Speech != "" && t.Speech != "Standard" && !slices.Contains(p.view.Voices, t.Speech) &&
		(current < 0 || t.Speech != p.view.Teams[current].Speech) {
		return nil, errors.New("Diese Stimme ist nicht installiert.")
	}
	// Preserve all unrelated record fields, including local statistics.
	r := data[t.Index*recordSize:][:recordSize]
	if err := putLabel(r[2:22], t.Name, 17); err != nil {
		return nil, err
	}
	if err := putLabel(r[68:102], t.Speech, 35); err != nil {
		return nil, err
	}
	for i, w := range t.Worms {
		w = strings.TrimSpace(w)
		if w == "" {
			return nil, errors.New("Gib jedem Wurm einen Namen.")
		}
		if err := putLabel(r[104+20*i:124+20*i], w, 17); err != nil {
			return nil, err
		}
	}
	binary.LittleEndian.PutUint32(r[384:], uint32(t.Strength))
	return data, nil
}

func (s Store) Team(t Team, action string) View {
	return s.update(func(p *profile) (string, error) {
		data, err := p.editTeam(t, action)
		if err != nil {
			return "", err
		}
		if _, err := decodeTeams(data); err != nil {
			return "", err
		}
		if err := p.writeTeams(data, action == "reset"); err != nil {
			return "", err
		}
		switch action {
		case "reset":
			return "Die Teams werden wieder aus der Installation gelesen.", nil
		case "undo":
			return "Private Teamliste aus der Sicherung wiederhergestellt.", nil
		}
		return "Private Teamliste gespeichert. Die Änderung gilt ab der nächsten Vorbereitung.", nil
	})
}
