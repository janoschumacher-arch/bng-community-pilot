package statefile

import (
	"errors"
	"syscall"
	"time"
)

// Check an existing destination only after readers allow its replacement.
// Prevent in-place edits during validation and close our own handle before
// MoveFileEx, which may otherwise fail even with FILE_SHARE_DELETE.
// As with Replace, the caller must serialize writers to this path.
func validate(path string, check func() error) (checkErr, openErr error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	const deleteAccess = 0x00010000
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|deleteAccess,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_DELETE, nil,
		syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err == nil {
		// The check may itself open ordinary readers without delete sharing.
		syscall.CloseHandle(handle)
		handle, err = syscall.CreateFile(name, syscall.GENERIC_READ,
			syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if err != nil {
			return nil, err
		}
		defer syscall.CloseHandle(handle)
	} else if err != syscall.ERROR_FILE_NOT_FOUND {
		return nil, err
	}
	return check(), nil
}

// Readers without FILE_SHARE_DELETE can briefly block rename or removal.
// Limit waits to 310 ms in total. Permanent errors still reach the caller.
func retry(path string, check, operation func() error) error {
	const (
		sharingViolation syscall.Errno = 32
		lockViolation    syscall.Errno = 33
	)
	for delay := 10 * time.Millisecond; ; delay *= 2 {
		var err error
		if check != nil {
			var checkErr error
			checkErr, err = validate(path, check)
			if checkErr != nil {
				return checkErr
			}
		}
		if err == nil {
			err = operation()
		}
		if err == nil || delay > 160*time.Millisecond {
			return err
		}
		if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) &&
			!errors.Is(err, sharingViolation) && !errors.Is(err, lockViolation) {
			return err
		}
		time.Sleep(delay)
	}
}
