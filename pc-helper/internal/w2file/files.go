// Package w2file reads the two files the PC game writes for a round and
// decides whether the round yields a report for the pilot. Offsets and rules
// follow the handoff description and the Android reference parser.
package w2file

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"
)

const (
	GameFile  = "GAME.DAT"
	StatsFile = "stats.dat"

	GameBytes   = 3284
	StatsBytes  = 4572
	fileVersion = 0x500
)

// maxRead caps how much of a file is read and hashed. The round files are a
// few kilobytes; anything larger is rejected by its size anyway.
const maxRead = 1 << 20

// ErrChangingRead marks a file whose metadata kept changing throughout ReadFile.
var ErrChangingRead = errors.New("Datei wurde während des Lesens wiederholt verändert")

// IsTransientReadError reports an active-write condition that a live observer
// may retry. Permanent filesystem errors remain terminal.
func IsTransientReadError(err error) bool {
	return errors.Is(err, ErrChangingRead) || isSharingViolation(err)
}

// FileState describes a file by size, modification time and content hash
// without keeping the content. The zero value is a missing file.
type FileState struct {
	Exists   bool
	Size     int64
	Modified time.Time
	Sum      [32]byte
}

// Same reports whether both states describe the same unchanged file.
func (s FileState) Same(other FileState) bool {
	return s.Exists == other.Exists && s.Size == other.Size && s.Modified.Equal(other.Modified) && s.Sum == other.Sum
}

// ReadFile returns the state of a file and a copy of its content. A missing
// file is a normal result, not an error.
func ReadFile(path string) (FileState, []byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return FileState{}, nil, nil
	}
	if err != nil {
		return FileState{}, nil, err
	}
	if !info.Mode().IsRegular() {
		return FileState{}, nil, fmt.Errorf("%s ist keine reguläre Datei", path)
	}
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return FileState{}, nil, nil
		}
		return FileState{}, nil, err
	}
	defer file.Close()
	for attempt := 0; attempt < 8; attempt++ {
		before, err := file.Stat()
		if err != nil {
			return FileState{}, nil, err
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return FileState{}, nil, err
		}
		content, err := io.ReadAll(io.LimitReader(file, maxRead+1))
		if err != nil {
			return FileState{}, nil, err
		}
		after, err := file.Stat()
		if err != nil {
			return FileState{}, nil, err
		}
		if before.Size() == after.Size() && before.ModTime().Equal(after.ModTime()) {
			state := FileState{Exists: true, Size: before.Size(), Modified: before.ModTime()}
			state.Sum = sha256.Sum256(content)
			if before.Size() > maxRead {
				content = content[:maxRead]
			}
			return state, content, nil
		}
	}
	return FileState{}, nil, fmt.Errorf("%s: %w", path, ErrChangingRead)
}
