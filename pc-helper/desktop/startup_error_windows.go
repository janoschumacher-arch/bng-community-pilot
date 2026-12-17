//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var procMessageBoxW = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")

func showStartupError(message string) {
	title, _ := syscall.UTF16PtrFromString("BnG-Pilot · Start nicht möglich")
	text, _ := syscall.UTF16PtrFromString(message)
	const mbIconError = 0x00000010
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), mbIconError)
}
