//go:build windows

package roundpc

import (
	"syscall"
	"time"
)

// creationTime runs while exec.Cmd still owns its process handle, before
// Wait can release it. The numeric PID alone could later be reused.
func creationTime(pid int) time.Time {
	const queryLimitedInformation = 0x1000
	handle, err := syscall.OpenProcess(queryLimitedInformation, false, uint32(pid))
	if err != nil {
		return time.Time{}
	}
	defer syscall.CloseHandle(handle)
	var created, exited, kernel, user syscall.Filetime
	if syscall.GetProcessTimes(handle, &created, &exited, &kernel, &user) != nil ||
		created == (syscall.Filetime{}) {
		return time.Time{}
	}
	return time.Unix(0, created.Nanoseconds()).UTC()
}
