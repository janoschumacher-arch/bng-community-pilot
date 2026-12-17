package library

import "syscall"

// MoveFile fails when the destination already exists. os.Rename can replace it.
func publishExclusive(tmp, path string) error {
	from, err := syscall.UTF16PtrFromString(tmp)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return syscall.MoveFile(from, to)
}
