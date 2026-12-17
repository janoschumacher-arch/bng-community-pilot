package diagnostics

import (
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// Only the build number and the installed evergreen runtime version may
// leave this function. Missing or malformed registry values are omitted.
func versions() (string, string) {
	windows := versionValue(syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, syscall.KEY_WOW64_64KEY, "CurrentBuildNumber")
	const key = `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	for _, hive := range []syscall.Handle{syscall.HKEY_LOCAL_MACHINE, syscall.HKEY_CURRENT_USER} {
		v := versionValue(hive, key, syscall.KEY_WOW64_32KEY, "pv")
		if webviewPattern.MatchString(v) {
			build, err := strconv.Atoi(strings.Split(v, ".")[2])
			if err == nil && build > 255 {
				return windows, v
			}
		}
	}
	return windows, ""
}

func versionValue(hive syscall.Handle, key string, view uint32, name string) string {
	k, err := syscall.UTF16PtrFromString(key)
	if err != nil {
		return ""
	}
	var h syscall.Handle
	if syscall.RegOpenKeyEx(hive, k, 0, syscall.KEY_QUERY_VALUE|view, &h) != nil {
		return ""
	}
	defer syscall.RegCloseKey(h)
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return ""
	}
	var value [32]uint16
	bytes := uint32(len(value) * 2)
	var kind uint32
	if syscall.RegQueryValueEx(h, n, nil, &kind, (*byte)(unsafe.Pointer(&value[0])), &bytes) != nil ||
		kind != syscall.REG_SZ || bytes < 2 || bytes%2 != 0 || bytes > uint32(len(value)*2) {
		return ""
	}
	return syscall.UTF16ToString(value[:bytes/2])
}
