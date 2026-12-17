package library

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"bngpilot/pc-helper/internal/pregame"
)

type Rule struct {
	Name         string `json:"name"`
	Profile      string `json:"profile"`
	Worms        int    `json:"worms"`
	Health       int    `json:"health"`
	TurnSeconds  int    `json:"turnSeconds"`
	RoundMinutes int    `json:"roundMinutes"`
	// Only present on edits from the UI. Empty Previous creates a new rule.
	Previous string `json:"previous,omitempty"`
	Revision string `json:"revision,omitempty"`
}

type RuleView struct {
	Items         []Rule             `json:"items"`
	Defaults      []pregame.Settings `json:"defaults"`
	Revision      string             `json:"revision"`
	Backup        bool               `json:"backup"`
	BackupCount   int                `json:"backupCount"`
	Problem       string             `json:"problem,omitempty"`
	BackupProblem string             `json:"backupProblem,omitempty"`
	Error         string             `json:"error"`
	Message       string             `json:"message"`
}

func (r Rule) settings() pregame.Settings {
	return pregame.Settings{Profile: r.Profile, Worms: r.Worms, Health: r.Health, TurnSeconds: r.TurnSeconds, RoundMinutes: r.RoundMinutes}
}

func validTitle(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && utf8.RuneCountInString(s) <= 40 &&
		strings.IndexFunc(s, func(c rune) bool { return !unicode.IsPrint(c) }) < 0
}

func ruleIndex(items []Rule, name string) int {
	return slices.IndexFunc(items, func(r Rule) bool { return strings.EqualFold(r.Name, name) })
}

func (s Store) Rules() RuleView { return s.rules("", nil) }
func (s Store) RestoreRules(revision string) RuleView {
	if revision == "" {
		return RuleView{Error: errConflict.Error()}
	}
	return s.rules(revision, nil)
}
func (s Store) SaveRule(r Rule) RuleView {
	return s.rules("", func(v *RuleView) error {
		if r.Revision != v.Revision {
			return errConflict
		}
		r.Name = strings.TrimSpace(r.Name)
		if !validTitle(r.Name) {
			return errors.New("Gib deinem Regelprofil einen Namen mit 1 bis 40 sichtbaren Zeichen.")
		}
		if !r.settings().ValidNumbers() {
			return errors.New("Prüfe Würmer, Lebenspunkte sowie Zug- und Rundenzeit.")
		}
		if !slices.ContainsFunc(v.Defaults, func(base pregame.Settings) bool { return base.Profile == r.Profile }) {
			return errors.New("Das Basisprofil fehlt oder ist ungültig. Wähle ein anderes.")
		}
		position := ruleIndex(v.Items, r.Previous)
		if r.Previous != "" && position < 0 {
			return errConflict
		}
		if existing := ruleIndex(v.Items, r.Name); existing >= 0 && existing != position {
			return errors.New("Ein Regelprofil mit diesem Namen ist bereits vorhanden.")
		}
		r.Previous, r.Revision = "", ""
		if position < 0 {
			v.Items = append(v.Items, r)
		} else {
			v.Items[position] = r
		}
		v.Message = "Regelprofil „" + r.Name + "“ gespeichert. Als Gastgeber kannst du es im freien Spiel auswählen."
		return nil
	})
}

func (s Store) DeleteRule(name, revision string) RuleView {
	return s.rules("", func(v *RuleView) error {
		i := ruleIndex(v.Items, name)
		if revision != v.Revision || i < 0 {
			return errConflict
		}
		v.Items = slices.Delete(v.Items, i, i+1)
		v.Message = "Regelprofil aus der privaten Bibliothek entfernt."
		return nil
	})
}

const (
	rulesFile    = "rules.json"
	rulesBackup  = "rules.backup.json"
	maxRuleBytes = 1 << 20
)

// A missing file is distinct from an empty list, damaged bytes and a
// file that cannot be safely read. Only the first two permit normal edits.
type ruleFile struct {
	raw   []byte
	items []Rule
	hash  string
}

func readRuleFile(path string) ruleFile {
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return ruleFile{}
	}
	raw, err := bounded(path, maxRuleBytes)
	if err != nil {
		return ruleFile{hash: "unreadable"}
	}
	return ruleFile{raw: raw, hash: digest(raw), items: decodeRuleItems(raw)}
}

// Match ruleIndex's EqualFold even for Unicode names with several case forms.
func ruleNameKey(name string) string {
	return strings.Map(func(r rune) rune {
		key := r
		for n := unicode.SimpleFold(r); n != r; n = unicode.SimpleFold(n) {
			key = min(key, n)
		}
		return key
	}, name)
}

func decodeRuleItems(raw []byte) []Rule {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if start, _ := decoder.Token(); start != json.Delim('[') {
		return nil
	}
	// Zero round minutes is legal. A missing, null or misspelled field must
	// not silently turn an incomplete record into an unlimited round.
	items := []Rule{}
	names := make(map[string]bool)
	for decoder.More() {
		if start, _ := decoder.Token(); start != json.Delim('{') {
			return nil
		}
		var r Rule
		fields := map[string]any{"name": &r.Name, "profile": &r.Profile, "worms": &r.Worms,
			"health": &r.Health, "turnSeconds": &r.TurnSeconds, "roundMinutes": &r.RoundMinutes}
		for decoder.More() {
			token, _ := decoder.Token()
			key, ok := token.(string)
			var value json.RawMessage
			if !ok || fields[key] == nil || decoder.Decode(&value) != nil ||
				bytes.Equal(value, []byte("null")) || json.Unmarshal(value, fields[key]) != nil {
				return nil
			}
			delete(fields, key) // reject duplicate keys
		}
		if end, _ := decoder.Token(); end != json.Delim('}') || len(fields) != 0 {
			return nil
		}
		name := ruleNameKey(r.Name)
		if !validTitle(r.Name) || !r.settings().ValidNumbers() || names[name] ||
			r.Profile == "" || !filepath.IsLocal(r.Profile) || filepath.Base(r.Profile) != r.Profile ||
			strings.ContainsAny(r.Profile, "/\\") {
			return nil
		}
		names[name] = true
		items = append(items, r)
	}
	return items
}

// Keep a byte-for-byte copy of parseable-size damage before the user's
// explicit recovery. Never open an existing path for writing.
func (p *profile) keepDamaged(f ruleFile) error {
	path := filepath.Join(p.root, "rules-damaged-"+f.hash+".json")
	return keepDamagedBytes(path, f.raw, maxRuleBytes)
}

func (p *profile) ruleView(main, backup ruleFile) RuleView {
	v := RuleView{Items: main.items, Defaults: pregame.RuleDefaults(p.game),
		Revision: p.revision("rules", main.hash, backup.hash), BackupCount: len(backup.items),
		Backup: backup.items != nil && backup.hash != main.hash && main.hash != "unreadable"}
	if backup.hash != "" && backup.items == nil {
		v.BackupProblem = "Die Sicherung der Regelprofile ist beschädigt oder nicht lesbar."
	}
	switch {
	case main.hash == "unreadable":
		v.Problem = "Die Datei der Regelprofile ist zu groß oder nicht sicher lesbar. Sie bleibt unverändert."
	case main.hash != "" && main.items == nil:
		v.Problem = "Die Datei der eigenen Regelprofile ist beschädigt."
	case main.hash == "" && backup.hash != "":
		v.Problem = "Die Datei der eigenen Regelprofile fehlt."
	}
	v.Error = v.Problem
	return v
}

// All names are values in a single per-installation file. Neither profile
// names nor UI-provided strings are used to construct paths.
func (s Store) rules(restore string, edit func(*RuleView) error) RuleView {
	mu.Lock()
	defer mu.Unlock()
	p, err := s.open()
	if err != nil {
		return RuleView{Error: err.Error()}
	}
	path, copyPath := filepath.Join(p.root, rulesFile), filepath.Join(p.root, rulesBackup)
	main, backup := readRuleFile(path), readRuleFile(copyPath)
	v := p.ruleView(main, backup)
	if restore == "" && edit == nil {
		return v
	}
	var next []byte
	if restore != "" {
		if !v.Backup || restore != v.Revision {
			return RuleView{Error: errConflict.Error()}
		}
		if main.hash != "" && main.items == nil && p.keepDamaged(main) != nil {
			return RuleView{Error: "Die beschädigte Datei konnte nicht gesichert werden. Es wurde nichts ersetzt."}
		}
		next = backup.raw
		v.Message = "Eigene Regelprofile aus der Sicherung wiederhergestellt."
	} else {
		if v.Problem != "" {
			return v
		}
		if err = edit(&v); err != nil {
			return RuleView{Error: err.Error()}
		}
		next, err = json.Marshal(v.Items)
		if err != nil || len(next) > maxRuleBytes || decodeRuleItems(next) == nil {
			return RuleView{Error: errWrite.Error()}
		}
		if backup.hash == "unreadable" || v.BackupProblem != "" && p.keepDamaged(backup) != nil {
			return RuleView{Error: "Die Sicherung ist nicht beschreibbar. Die Regelprofile bleiben unverändert."}
		}
	}
	unchanged := func() bool { return readRuleFile(path).hash == main.hash && readRuleFile(copyPath).hash == backup.hash }
	if !unchanged() {
		return RuleView{Error: errConflict.Error()}
	}
	if !bytes.Equal(next, main.raw) {
		// Seed the first backup. A damaged or missing main file must never
		// replace a good backup, even during explicit recovery.
		saved := main.raw
		if main.items == nil {
			saved = next
		}
		changedBackup := !bytes.Equal(saved, backup.raw)
		if changedBackup {
			if atomicWrite(copyPath, saved) != nil {
				return RuleView{Error: errWrite.Error()}
			}
			backup.hash = digest(saved)
		}
		if !unchanged() {
			err = errConflict
		} else {
			err = atomicWrite(path, next)
		}
		if err != nil {
			// A sharing violation during restore must not lose the user's
			// earlier backup. Leave any externally changed copy alone.
			if changedBackup && backup.items != nil && readRuleFile(copyPath).hash == backup.hash {
				if atomicWrite(copyPath, backup.raw) != nil {
					return RuleView{Error: "Schreiben fehlgeschlagen. Prüfe die Hauptdatei und die Sicherung."}
				}
			}
			return RuleView{Error: err.Error()}
		}
	}
	result := p.ruleView(readRuleFile(path), readRuleFile(copyPath))
	if result.Revision != p.revision("rules", digest(next), backup.hash) {
		return RuleView{Error: errConflict.Error()}
	}
	result.Message = v.Message
	return result
}
