// Package gamepath finds installation directory candidates without running
// game software, traversing arbitrary trees or following network redirects.
// The caller validates the game and chooses which installation to use.
package gamepath

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const fileAttributeOffline = 0x1000 // FILE_ATTRIBUTE_OFFLINE, avoid recalling offline files

var (
	kernel       = syscall.NewLazyDLL("kernel32.dll")
	queryDevice  = kernel.NewProc("QueryDosDeviceW")
	getDriveType = kernel.NewProc("GetDriveTypeW")
)

// Check the Windows device mapping *before* touching the drive. A mapped
// drive letter can be a disconnected share. A SUBST alias can also hide
// a reparse point in its prefix.
func localDisk(root string) bool {
	name, err := syscall.UTF16PtrFromString(root[:2])
	if err != nil {
		return false
	}
	var buf [1024]uint16
	n, _, _ := queryDevice.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || !strings.HasPrefix(syscall.UTF16ToString(buf[:n]), `\Device\HarddiskVolume`) {
		return false
	}
	drive, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return false
	}
	kind, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(drive)))
	return kind == 3 // DRIVE_FIXED
}

// IsLocal accepts absolute paths on a local disk. Missing components are
// allowed so that callers can distinguish an absent installation from an
// unsafe one. Inspect every existing prefix, including the final item.
func IsLocal(path string) bool {
	return localPath(path, localDisk, syscall.GetFileAttributes)
}

func localPath(path string, disk func(string) bool, attrs func(*uint16) (uint32, error)) bool {
	path = filepath.FromSlash(path)
	if len(path) < 3 || !isLetter(path[0]) || path[1:3] != `:\` ||
		strings.ContainsAny(path[2:], "\x00:*?\"<>|") {
		return false
	}
	parts := strings.Split(strings.TrimRight(path[3:], `\`), `\`)
	for _, part := range parts {
		if part != "" && (!filepath.IsLocal(part) || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ")) {
			return false
		}
	}
	if !disk(path[:3]) {
		return false
	}
	prefix := path[:3]
	for _, part := range parts {
		if part == "" {
			continue
		}
		prefix = filepath.Join(prefix, part)
		p, err := syscall.UTF16PtrFromString(prefix)
		if err != nil {
			return false
		}
		bits, err := attrs(p)
		if err != nil {
			return err == syscall.ERROR_FILE_NOT_FOUND || err == syscall.ERROR_PATH_NOT_FOUND
		}
		if bits&(syscall.FILE_ATTRIBUTE_REPARSE_POINT|fileAttributeOffline) != 0 {
			return false
		}
	}
	return true
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

// Candidates returns existing, distinct local directories. Registry keys
// are hints, never proof of a supported installation.
func Candidates() []string {
	var roots []string
	for drive := 'A'; drive <= 'Z'; drive++ {
		root := string(drive) + `:\`
		if localDisk(root) {
			roots = append(roots, root)
		}
	}
	profile, _ := os.UserHomeDir()
	programs := []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramW6432")}
	return find(registered(), roots, programs, userParents(profile), func(path string) bool {
		if !IsLocal(path) {
			return false
		}
		info, err := os.Stat(path)
		return err == nil && info.IsDir()
	})
}

// Only inspect a finite set of known directory names. Probe a parent once
// and skip its suffixes if the parent doesn't exist.
func find(reg, drives, programs, parents []string, isDir func(string) bool) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(path string) {
		if !filepath.IsAbs(path) {
			return
		}
		path = filepath.Clean(path)
		key := strings.ToLower(path)
		if !seen[key] {
			seen[key] = true
			if isDir(path) {
				out = append(out, path)
			}
		}
	}
	for _, path := range reg {
		add(path)
	}
	for _, root := range drives {
		parents = append(parents, root)
		for _, child := range []string{"Games", "Spiele", "GOG Games", `GOG Galaxy\Games`, "GOG.com", "Team17"} {
			parents = append(parents, filepath.Join(root, child))
		}
		programs = append(programs, filepath.Join(root, "Program Files"), filepath.Join(root, "Program Files (x86)"))
	}
	for _, program := range programs {
		if !filepath.IsAbs(program) {
			continue
		}
		parents = append(parents, program)
		for _, child := range []string{"GOG.com", "GOG Games", `GOG Galaxy\Games`, "Team17", "Team17 Software Ltd"} {
			parents = append(parents, filepath.Join(program, child))
		}
	}
	visited := make(map[string]bool)
	for _, parent := range parents {
		key := strings.ToLower(filepath.Clean(parent))
		if visited[key] {
			continue
		}
		visited[key] = true
		if !isDir(parent) {
			continue
		}
		for _, game := range []string{"Worms 2", "Worms2", "Worms 2 Plus", "Worms2 Plus", "Worms2Plus", "Worms 2+"} {
			add(filepath.Join(parent, game))
		}
	}
	return out
}

// Some games live under Documents/<collection>/Games. List only this
// single local level. Never recurse, inspect document contents or follow
// redirected/cloud directories.
func userParents(home string) []string {
	if !filepath.IsAbs(home) {
		return nil
	}
	docs := filepath.Join(home, "Documents")
	parents := []string{filepath.Join(home, "Games"), filepath.Join(home, "GOG Games"), filepath.Join(docs, "Games"), filepath.Join(docs, "My Games")}
	if !IsLocal(docs) {
		return parents
	}
	dir, err := os.Open(docs)
	if err != nil {
		return parents
	}
	defer dir.Close()
	items, _ := dir.ReadDir(128)
	for _, entry := range items {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := strings.ToLower(entry.Name())
		if strings.HasPrefix(name, "onedrive") || name == "dropbox" || name == "google drive" || name == "icloud drive" {
			continue
		}
		parents = append(parents, filepath.Join(docs, entry.Name(), "Games"))
	}
	return parents
}
