package library

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"bngpilot/pc-helper/internal/pregame"
)

const maskBytes = pregame.Width * pregame.Height / 8

var (
	errDuplicateMap = errors.New("Dieser Kartenname ist belegt. Wähle einen anderen Namen.")
	errMapName      = errors.New("Wähle einen Namen aus 1 bis 41 Buchstaben, Ziffern, Bindestrichen, Punkten, Leerzeichen oder Unterstrichen.")
	errMask         = errors.New("Die Karte braucht begehbaren Boden und freien Himmel.")
)

// A device name followed by an extension may pass IsLocal on recent Windows
// versions. Validate the stem separately, including names such as CON .old.
func validLevelName(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	return levelName.MatchString(name) && filepath.IsLocal(strings.TrimRight(base, " ")) && filepath.IsLocal(name+".lev")
}

type Level struct {
	Name     string `json:"name"`
	Theme    string `json:"theme"`
	Water    string `json:"water"`
	Mask     string `json:"mask"`
	Local    bool   `json:"local"`
	Revision string `json:"revision"`
	Error    string `json:"error"`
}

// Inspect only files from the private directory, never an arbitrary UI path.
// A broken file still gets an identity so its owner can explicitly remove it.
func (p *profile) inspectMap(path string) (hash, problem string) {
	raw, err := bounded(path, 1<<20)
	if err != nil {
		info, statErr := os.Lstat(path)
		if statErr != nil || !info.Mode().IsRegular() {
			return "", errRead.Error()
		}
		return fmt.Sprintf("unreadable:%d:%d", info.Size(), info.ModTime().UnixNano()), err.Error()
	}
	hash = digest(raw)
	terrain, err := pregame.DecodeTerrain(raw)
	if err != nil {
		return hash, err.Error()
	}
	if !slices.Contains(p.view.Themes, terrain.Theme) || !slices.Contains(p.view.Waters, terrain.Water) {
		return hash, "Das Gelände oder Wasser ist nicht installiert."
	}
	return hash, ""
}

// Group active private LEVs and their last backup, including deleted maps.
// Neither the presence of a backup nor a failed read selects a replacement.
func (p *profile) loadMaps() error {
	installed := make(map[string]string)
	var originals []Entry
	levels, err := os.ReadDir(filepath.Join(p.game, "LEVELS"))
	if err != nil && !os.IsNotExist(err) {
		return errRead
	}
	for _, f := range levels {
		ext := filepath.Ext(f.Name())
		name := strings.TrimSuffix(f.Name(), ext)
		if f.Type().IsRegular() && strings.EqualFold(ext, ".lev") && validLevelName(name) {
			installed[strings.ToLower(name)] = name
			originals = append(originals, Entry{Name: name})
		}
	}
	files, err := os.ReadDir(p.root)
	if err != nil {
		return errRead
	}
	keys := make(map[string]int)
	for _, f := range files {
		file := f.Name()
		stem := strings.TrimSuffix(file, ".backup")
		ext := filepath.Ext(stem)
		name := strings.TrimSuffix(stem, ext)
		if !strings.EqualFold(ext, ".lev") || !validLevelName(name) || !f.Type().IsRegular() {
			continue
		}
		key := strings.ToLower(name)
		i, ok := keys[key]
		if !ok {
			i = len(p.view.Levels)
			keys[key] = i
			p.view.Levels = append(p.view.Levels, Entry{Name: name, Local: true, Archived: true, Conflict: installed[key] != ""})
		}
		m := &p.view.Levels[i]
		if stem != file {
			m.Backup = true
			m.backupHash, m.BackupProblem = p.inspectMap(filepath.Join(p.root, file))
		} else {
			m.Name, m.Archived = name, false
			m.activeHash, m.Problem = p.inspectMap(filepath.Join(p.root, file))
		}
	}
	parts := []string{"maps"}
	for i := range p.view.Levels {
		m := &p.view.Levels[i]
		m.Revision = p.revision("map", m.Name, m.activeHash, m.backupHash, m.Problem, m.BackupProblem, installed[strings.ToLower(m.Name)])
		parts = append(parts, m.Revision)
	}
	for _, m := range originals {
		parts = append(parts, m.Name)
		if i, ok := keys[strings.ToLower(m.Name)]; ok && !p.view.Levels[i].Archived {
			continue // never expose two entries with one selectable name
		}
		p.view.Levels = append(p.view.Levels, m)
	}
	p.view.MapRevision = p.revision(parts...)
	return nil
}

func (p *profile) checkCapacity() error {
	count := 0
	for _, level := range p.view.Levels {
		if level.Local && !level.Archived {
			count++
		}
	}
	if count >= maxMaps {
		return fmt.Errorf("Die private Bibliothek ist auf %d Karten begrenzt.", maxMaps)
	}
	return nil
}

func (p *profile) level(name string) (Entry, bool) {
	for _, entry := range p.view.Levels {
		if strings.EqualFold(entry.Name, name) && !(entry.Archived && entry.Conflict) {
			return entry, true
		}
	}
	return Entry{}, false
}

func (s Store) Map(name string) Level {
	mu.Lock()
	defer mu.Unlock()
	p, err := s.open()
	if err != nil {
		return Level{Error: err.Error()}
	}
	if err = p.load(); err != nil {
		return Level{Error: err.Error()}
	}
	entry, ok := p.level(name)
	if !ok || entry.Archived {
		return Level{Error: errConflict.Error()}
	}
	if entry.Problem != "" {
		return Level{Error: entry.Problem}
	}
	base := filepath.Join(p.game, "LEVELS")
	if entry.Local {
		base = p.root
	}
	raw, err := bounded(filepath.Join(base, entry.Name+".lev"), 1<<20)
	if err != nil {
		return Level{Error: err.Error()}
	}
	terrain, err := pregame.DecodeTerrain(raw)
	if err != nil {
		return Level{Error: err.Error()}
	}
	if len(terrain.Grafitti) != maskBytes+15 {
		return Level{Error: "Diese Karte wird erst beim Start erzeugt und hat keine editierbare Maske."}
	}
	revision := p.view.MapRevision
	if entry.Local {
		if digest(raw) != entry.activeHash {
			return Level{Error: errConflict.Error()}
		}
		revision = entry.Revision
	}
	return Level{Name: entry.Name, Local: entry.Local, Revision: revision, Theme: terrain.Theme, Water: terrain.Water,
		Mask: base64.StdEncoding.EncodeToString(terrain.Grafitti[15:])}
}

// The editor uses the IMG bit order (least significant bit first). LEV stores
// the same 1920 x 696 mask most significant bit first.
func pack(level Level) ([]byte, error) {
	if !validLevelName(level.Name) {
		return nil, errMapName
	}
	if !mediaName.MatchString(level.Theme) || !mediaName.MatchString(level.Water) {
		return nil, errRead
	}
	if len(level.Mask) != base64.StdEncoding.EncodedLen(maskBytes) {
		return nil, errMask
	}
	mask, err := base64.StdEncoding.Strict().DecodeString(level.Mask)
	if err != nil || len(mask) != maskBytes || bytes.Count(mask, []byte{0}) == maskBytes || bytes.Count(mask, []byte{255}) == maskBytes {
		return nil, errMask
	}
	le := binary.LittleEndian
	data := le.AppendUint16(nil, 0x0101)
	for _, v := range []uint32{0, 3876, 50, 0, 50} {
		data = le.AppendUint32(data, v)
	}
	field := func(v string) { data = append(data, byte(len(v))); data = append(data, v...) }
	field("000000003200")
	field("00000F24")
	field(level.Name)
	data = append(data, 1)
	field(level.Theme)
	field(level.Water)
	data = le.AppendUint16(data, pregame.Width)
	data = le.AppendUint16(data, pregame.Height)
	for _, b := range mask {
		data = append(data, bits.Reverse8(b))
	}
	var output bytes.Buffer
	z := gzip.NewWriter(&output)
	if _, err = z.Write(data); err != nil {
		return nil, errWrite
	}
	if z.Close() != nil {
		return nil, errWrite
	}
	checked, err := pregame.DecodeTerrain(output.Bytes())
	if err != nil {
		return nil, err
	}
	if len(checked.Grafitti) != 15+maskBytes || !bytes.Equal(mask, checked.Grafitti[15:]) {
		return nil, errMask
	}
	return output.Bytes(), nil
}

func (s Store) SaveMap(l Level) View {
	return s.update(func(p *profile) (string, error) {
		l.Name = strings.TrimSpace(l.Name)
		if !slices.Contains(p.view.Themes, l.Theme) || !slices.Contains(p.view.Waters, l.Water) {
			return "", errors.New("Dieses Gelände oder Wasser fehlt in der Installation.")
		}
		original, exists := p.level(l.Name)
		// A new drawing can reuse a deleted name without touching its
		// backup. An old overwrite request must never recreate that name.
		if exists && original.Archived && !original.Conflict && !l.Local {
			exists = false
			l.Name = original.Name
		}
		if exists {
			if !original.Local || original.Conflict || original.Archived || !l.Local {
				return "", errDuplicateMap
			}
			if l.Revision != original.Revision || original.Problem != "" {
				return "", errConflict
			}
			l.Name = original.Name
		} else {
			if l.Local || l.Revision != p.view.MapRevision {
				return "", errConflict
			}
			if err := p.checkCapacity(); err != nil {
				return "", err
			}
		}
		data, err := pack(l)
		if err != nil {
			return "", err
		}
		path := filepath.Join(p.root, l.Name+".lev")
		if exists {
			old, err := bounded(path, 1<<20)
			if err != nil || original.activeHash != digest(old) {
				return "", errConflict
			}
			if err := atomicWrite(path+".backup", old); err != nil {
				return "", err
			}
		} else if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return "", errDuplicateMap
		}
		if err := atomicWrite(path, data); err != nil {
			return "", err
		}
		return "Karte „" + l.Name + "“ gespeichert. Du kannst sie in der nächsten freien Partie auswählen.", nil
	})
}

func (s Store) DeleteMap(name, revision string) View {
	return s.update(func(p *profile) (string, error) {
		entry, ok := p.level(name)
		if !ok || !entry.Local || entry.Archived || entry.Revision != revision {
			return "", errConflict
		}
		path := filepath.Join(p.root, entry.Name+".lev")
		if entry.Problem != "" && entry.Backup && entry.BackupProblem == "" {
			// An unusable copy must not replace the last good backup.
			if os.Remove(path) != nil {
				return "", errWrite
			}
		} else if os.Rename(path, path+".backup") != nil {
			return "", errWrite
		}
		return "Karte aus der privaten Bibliothek entfernt.", nil
	})
}

func (s Store) RestoreMap(name, revision string) View {
	return s.update(func(p *profile) (string, error) {
		m, ok := p.level(name)
		if !ok || !m.Local || m.Conflict || !m.Backup || m.BackupProblem != "" || m.Revision != revision {
			return "", errConflict
		}
		path := filepath.Join(p.root, m.Name+".lev")
		backup, err := bounded(path+".backup", 1<<20)
		if err != nil || digest(backup) != m.backupHash {
			return "", errConflict
		}
		var old []byte
		if m.Archived {
			if err := p.checkCapacity(); err != nil {
				return "", err
			}
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				return "", errConflict
			}
		} else if m.Problem == "" {
			old, err = bounded(path, 1<<20)
			if err != nil || digest(old) != m.activeHash {
				return "", errConflict
			}
		}
		if err := atomicWrite(path, backup); err != nil {
			return "", err
		}
		if old != nil && atomicWrite(path+".backup", old) != nil {
			return "Karte wiederhergestellt. Die vorherige Version ließ sich nicht sichern.", nil
		}
		return "Karte „" + m.Name + "“ wiederhergestellt. Sie gilt ab der nächsten Vorbereitung.", nil
	})
}
