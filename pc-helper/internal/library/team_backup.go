package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"bngpilot/pc-helper/internal/statefile"
)

// The last team may have been deleted deliberately. Zero bytes then means
// a valid empty list, distinct from a missing file or a partial record.
type teamSource struct {
	raw   []byte
	items []Team
	hash  string
}

const unreadableTeams = "unreadable"

func readTeamSource(path string) teamSource {
	dir := filepath.Dir(path)
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return teamSource{}
	}
	if real, err := directory(dir); err != nil || !strings.EqualFold(real, dir) {
		return teamSource{hash: unreadableTeams}
	}
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return teamSource{}
	}
	raw, err := bounded(path, maxTeams)
	if err != nil {
		return teamSource{hash: unreadableTeams}
	}
	items, _ := decodeTeams(raw) // A failed decode leaves the original bytes available for recovery.
	return teamSource{raw: raw, items: items, hash: digest(raw)}
}

type teamFiles struct {
	original, local, backup teamSource
}

func (p *profile) readTeamFiles() teamFiles {
	return teamFiles{
		original: readTeamSource(filepath.Join(p.game, "TEAMS", teamFile)),
		local:    readTeamSource(filepath.Join(p.root, teamFile)),
		backup:   readTeamSource(filepath.Join(p.root, backupFile)),
	}
}

func (f teamFiles) active() teamSource {
	// No private file is also the normal state after an explicit reset.
	if f.local.hash == "" {
		return f.original
	}
	return f.local
}

func (p *profile) teamRevision(f teamFiles) string {
	return p.revision("teams", f.original.hash, f.local.hash, f.backup.hash)
}

func (p *profile) loadTeams() {
	f := p.readTeamFiles()
	p.teams = f
	current := f.active()
	v := &p.view
	v.Revision = p.teamRevision(f)
	v.Local = f.local.hash != ""
	v.Teams = current.items
	v.BackupCount = len(f.backup.items)
	v.Backup = current.hash != unreadableTeams && f.backup.items != nil && current.hash != f.backup.hash
	v.CanReset = v.Local && f.original.items != nil && current.hash != unreadableTeams && f.backup.hash != unreadableTeams
	if f.backup.hash != "" && f.backup.items == nil {
		v.BackupProblem = "Die Sicherung der Teamliste ist beschädigt oder nicht sicher lesbar."
	}
	// Keep the map and rule editors accessible. Only team writes and starting
	// a round need to stop when the selected team source is damaged.
	switch {
	case current.hash == unreadableTeams:
		v.TeamProblem = "Die Teamdatei ist zu groß oder nicht sicher lesbar. Sie bleibt unverändert."
	case current.items == nil && v.Local:
		v.TeamProblem = "Die private Teamdatei ist beschädigt."
	case current.items == nil && current.hash != "":
		v.TeamProblem = "Die Teamdatei der Installation ist beschädigt."
	case current.hash == "" && f.backup.hash != "":
		v.TeamProblem = "Die Teamdatei fehlt in der Installation und im privaten Profil."
	}
}

func (p *profile) keepTeamDamage(f teamSource) error {
	path := filepath.Join(p.root, "Teams-damaged-"+f.hash+".ST1")
	if keepDamagedBytes(path, f.raw, maxTeams) != nil {
		return errors.New("Die beschädigte Teamdatei konnte nicht gesichert werden. Es wurde nichts ersetzt.")
	}
	return nil
}

func stageTeamRestore(root string, source teamSource) (string, error) {
	return stageBytes(root, "Teams-restore-"+source.hash+"-*.ST1", source.raw)
}

// Stage the bytes only once. A retry after a sharing violation must still
// belong to this revision and publish exactly the file we staged.
func replaceTeams(path string, data []byte, restore string, check func() error) error {
	tmp := restore
	if tmp == "" {
		var err error
		tmp, err = stageBytes(filepath.Dir(path), ".library-*", data)
		if err != nil {
			return err
		}
	}
	want := digest(data)
	err := statefile.ReplaceChecked(tmp, path, func() error {
		if readTeamSource(tmp).hash != want {
			return errWrite
		}
		return check()
	})
	if err != nil {
		if restore == "" {
			os.Remove(tmp)
		}
		if err != errConflict {
			return errWrite
		}
	}
	return err
}

// The caller holds mu and has validated the action, revision and output.
// Preserve the exact previous records, including scores and unused fields.
func (p *profile) writeTeams(next []byte, reset bool) error {
	f := p.teams
	if f.local.hash == unreadableTeams || f.backup.hash == unreadableTeams {
		return errors.New("Teamdatei oder Sicherung nicht sicher lesbar. Es wurde nichts ersetzt.")
	}
	path, backup := filepath.Join(p.root, teamFile), filepath.Join(p.root, backupFile)
	current, previous := f.active(), f.backup
	nextHash := digest(next)
	if !reset && nextHash == f.local.hash {
		return nil
	}
	// Never rotate damaged private bytes into a usable backup. Resetting an
	// identical local copy need not displace an earlier, different backup.
	rotate := current.items != nil && current.hash != nextHash && current.hash != previous.hash
	if f.local.hash != "" && f.local.items == nil {
		if err := p.keepTeamDamage(f.local); err != nil {
			return err
		}
	}
	if rotate && previous.hash != "" && previous.items == nil {
		if err := p.keepTeamDamage(previous); err != nil {
			return err
		}
	}
	check := func() error {
		if p.teamRevision(p.readTeamFiles()) != p.teamRevision(f) {
			return errConflict
		}
		return nil
	}
	// An undo swaps two valid files. Keep the incoming list on disk before
	// rotating the backup. A process exit between the two renames then
	// leaves a complete, identifiable restore file in the private profile.
	var restore string
	if rotate && previous.hash == nextHash && !reset {
		tmp, err := stageTeamRestore(p.root, previous)
		if err != nil {
			return err
		}
		restore = tmp
		defer func() {
			// A failed rollback must leave the only copy available.
			if restore != "" && readTeamSource(backup).hash == previous.hash {
				os.Remove(restore)
			}
		}()
	}
	if rotate {
		if err := replaceTeams(backup, current.raw, "", check); err != nil {
			return err
		}
		f.backup = current
	}
	var err error
	if reset {
		err = statefile.RemoveChecked(path, check)
		if err != nil && err != errConflict {
			err = errWrite
		}
		f.local.hash = ""
	} else {
		err = replaceTeams(path, next, restore, check)
		if err == nil {
			restore = ""
		}
		f.local.hash = nextHash
	}
	if err != nil {
		// A sharing violation may prevent the second replacement. Roll back
		// only our own intermediate copy, never another writer's new backup.
		if rotate && readTeamSource(backup).hash == current.hash {
			ownBackup := func() error {
				if readTeamSource(backup).hash != current.hash {
					return errConflict
				}
				return nil
			}
			var rollback error
			if previous.hash == "" {
				rollback = statefile.RemoveChecked(backup, ownBackup)
			} else {
				rollback = replaceTeams(backup, previous.raw, "", ownBackup)
			}
			if rollback != nil {
				return errors.New("Schreiben fehlgeschlagen. Prüfe die Teamdatei und die Sicherung.")
			}
		}
		return err
	}
	return check()
}
