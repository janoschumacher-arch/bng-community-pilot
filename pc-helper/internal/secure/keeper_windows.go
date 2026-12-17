//go:build windows

package secure

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	crypt32            = syscall.NewLazyDLL("crypt32.dll")
	cryptProtectData   = crypt32.NewProc("CryptProtectData")
	cryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	localFree          = kernel32.NewProc("LocalFree")
)

// cryptProtectUIForbidden keeps DPAPI from showing any dialog.
const cryptProtectUIForbidden = 0x1

// entropy binds the protection to this program and purpose.
var entropy = []byte("BnG-Pilot PC-Report: Sitzungstoken, Version 1")

// dataBlob has the layout of the Windows DATA_BLOB.
type dataBlob struct {
	size uint32
	data *byte
}

// NewKeeper stores the token protected by DPAPI in a file: only the Windows
// account that stored it can read it back.
func NewKeeper(path string) Keeper {
	return &fileKeeper{path: path, protector: dpapi{}, kind: "Windows-DPAPI, an dein Windows-Konto gebunden"}
}

type dpapi struct{}

func newBlob(data []byte) dataBlob {
	if len(data) == 0 {
		return dataBlob{}
	}
	return dataBlob{size: uint32(len(data)), data: &data[0]}
}

func (dataBlob) free(blob dataBlob) {
	if blob.data != nil {
		_, _, _ = localFree.Call(uintptr(unsafe.Pointer(blob.data)))
	}
}

func blobBytes(blob dataBlob) []byte {
	if blob.size == 0 || blob.data == nil {
		return nil
	}
	out := make([]byte, blob.size)
	copy(out, unsafe.Slice(blob.data, int(blob.size)))
	return out
}

func (dpapi) Protect(data []byte) ([]byte, error) {
	in := newBlob(data)
	salt := newBlob(entropy)
	var out dataBlob
	result, _, err := cryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)), 0, uintptr(unsafe.Pointer(&salt)), 0, 0,
		cryptProtectUIForbidden, uintptr(unsafe.Pointer(&out)))
	// The input must not be collected while Windows reads it.
	runtime.KeepAlive(data)
	if result == 0 {
		return nil, fmt.Errorf("Windows (DPAPI) konnte das Token nicht schützen: %w", err)
	}
	defer out.free(out)
	return blobBytes(out), nil
}

func (dpapi) Unprotect(data []byte) ([]byte, error) {
	in := newBlob(data)
	salt := newBlob(entropy)
	var out dataBlob
	result, _, err := cryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)), 0, uintptr(unsafe.Pointer(&salt)), 0, 0,
		cryptProtectUIForbidden, uintptr(unsafe.Pointer(&out)))
	runtime.KeepAlive(data)
	if result == 0 {
		return nil, fmt.Errorf("Windows (DPAPI) konnte das Token nicht freigeben: %w", err)
	}
	defer out.free(out)
	return blobBytes(out), nil
}
