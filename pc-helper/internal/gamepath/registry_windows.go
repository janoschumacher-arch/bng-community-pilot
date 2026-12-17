package gamepath

import (
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

const (
	gog       = `SOFTWARE\GOG.com\Games`
	uninstall = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`
)

var gameName = regexp.MustCompile(`(?i)^worms[ _-]*2(?:$|[^a-z0-9]|plus)`)
var expandEnv = kernel.NewProc("ExpandEnvironmentStringsW")

// Numeric GOG IDs and installer GUIDs can vary. Read title metadata first,
// and only collect paths for this game. Registry data is never executed.
func registered() []string {
	var paths []string
	for _, hive := range []syscall.Handle{syscall.HKEY_CURRENT_USER, syscall.HKEY_LOCAL_MACHINE} {
		for _, view := range []uint32{syscall.KEY_WOW64_32KEY, syscall.KEY_WOW64_64KEY} {
			for _, key := range []string{
				`SOFTWARE\Team17\Worms 2`, `SOFTWARE\Team17\Worms2`,
				`SOFTWARE\Team17 Software Ltd\Worms 2`, `SOFTWARE\Team17 Software Ltd\Worms2`,
				`SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\worms2.exe`,
			} {
				readKey(hive, key, view, func(k syscall.Handle) { paths = append(paths, gamePaths("", "", reader(k))...) })
			}
			for _, key := range []string{gog, uninstall} {
				readKey(hive, key, view, func(k syscall.Handle) {
					for _, sub := range subkeys(k) {
						readKey(k, sub, view, func(child syscall.Handle) {
							paths = append(paths, gamePaths(key, sub, reader(child))...)
						})
					}
				})
			}
		}
	}
	return paths
}

func gamePaths(key, sub string, read func(string) string) []string {
	if key != "" && !gameName.MatchString(sub) && !gameName.MatchString(read("DisplayName")) &&
		(key != gog || !gameName.MatchString(read("gameName")) && !gameName.MatchString(read("gameID")) && !gameName.MatchString(filepath.Base(read("path")))) {
		return nil
	}
	var paths []string
	for _, name := range []string{"InstallLocation", "InstallPath", "InstallDir", "Path", "GamePath", "WorkingDir", "exe", "DisplayIcon", ""} {
		value := strings.TrimSpace(read(name))
		if name == "DisplayIcon" {
			if i := strings.LastIndexByte(value, ','); i >= 0 {
				value = value[:i]
			}
		}
		value = strings.Trim(value, `"`)
		if !filepath.IsAbs(value) {
			continue
		}
		if strings.EqualFold(filepath.Ext(value), ".exe") {
			value = filepath.Dir(value)
		}
		paths = append(paths, value)
	}
	return paths
}

func readKey(parent syscall.Handle, name string, view uint32, use func(syscall.Handle)) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return
	}
	var k syscall.Handle
	if syscall.RegOpenKeyEx(parent, p, 0, syscall.KEY_READ|view, &k) != nil {
		return
	}
	defer syscall.RegCloseKey(k)
	use(k)
}

func subkeys(k syscall.Handle) []string {
	// Registry enumeration must stay on a single Windows thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var keys []string
	var buf [256]uint16
	for i := uint32(0); i < 8192; i++ {
		n := uint32(len(buf))
		if syscall.RegEnumKeyEx(k, i, &buf[0], &n, nil, nil, nil, nil) != nil {
			break
		}
		keys = append(keys, syscall.UTF16ToString(buf[:n]))
	}
	return keys
}

func reader(k syscall.Handle) func(string) string {
	return func(name string) string {
		p, err := syscall.UTF16PtrFromString(name)
		if err != nil {
			return ""
		}
		var buf [2048]uint16
		var typ uint32
		n := uint32(len(buf) * 2)
		if syscall.RegQueryValueEx(k, p, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n) != nil || n%2 != 0 || n == 0 || n > uint32(len(buf)*2) {
			return ""
		}
		switch typ {
		case syscall.REG_SZ:
			return syscall.UTF16ToString(buf[:n/2])
		case syscall.REG_EXPAND_SZ:
			if buf[n/2-1] != 0 {
				return ""
			}
			var expanded [2048]uint16
			size, _, _ := expandEnv.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&expanded[0])), uintptr(len(expanded)))
			if size != 0 && size <= uintptr(len(expanded)) {
				return syscall.UTF16ToString(expanded[:size])
			}
		}
		return ""
	}
}
