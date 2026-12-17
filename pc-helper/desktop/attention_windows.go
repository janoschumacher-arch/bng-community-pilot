//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	taskbar        = syscall.NewLazyDLL("user32.dll")
	enumWindows    = taskbar.NewProc("EnumWindows")
	windowOwner    = taskbar.NewProc("GetWindowThreadProcessId")
	minimized      = taskbar.NewProc("IsIconic")
	flashWindow    = taskbar.NewProc("FlashWindowEx")
	visitMinimized = syscall.NewCallback(flashOwnWindow)
)

type flashInfo struct {
	size                  uint32
	window                uintptr
	flags, count, timeout uint32
}

func flashMinimized() {
	enumWindows.Call(visitMinimized, uintptr(os.Getpid()))
}

// Never activate, raise, restore or change the title of a game or other
// client. Only request three taskbar flashes for our own minimized window.
func flashOwnWindow(window, process uintptr) uintptr {
	var pid uint32
	windowOwner.Call(window, uintptr(unsafe.Pointer(&pid)))
	if uintptr(pid) != process {
		return 1
	}
	if iconic, _, _ := minimized.Call(window); iconic == 0 {
		return 1
	}
	const tray = 2
	info := flashInfo{window: window, flags: tray, count: 3}
	info.size = uint32(unsafe.Sizeof(info))
	flashWindow.Call(uintptr(unsafe.Pointer(&info)))
	return 0
}
