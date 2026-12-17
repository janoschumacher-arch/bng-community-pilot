//go:build windows

package watch

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// createNoWindow keeps the query invisible; the helper shows the state itself.
const createNoWindow = 0x08000000

// query lists the game processes through WMI as one JSON line. It is a single
// line: the command line carries it as one argument.
const query = "$ErrorActionPreference = 'Stop'; " +
	"[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; " +
	"$items = @(Get-CimInstance -Query \"SELECT ProcessId,ExecutablePath,CreationDate FROM Win32_Process WHERE Name='worms2.exe'\" | " +
	"ForEach-Object { [pscustomobject]@{ pid = [int]$_.ProcessId; path = [string]$_.ExecutablePath; " +
	"started = $(if ($_.CreationDate) { ([DateTimeOffset]$_.CreationDate).ToUniversalTime().ToString('o') } else { '' }) } }); " +
	"ConvertTo-Json -InputObject $items -Compress"

type powershellLister struct{}

// The common pre-launch case has no game. Starting a separate PowerShell
// and CIM query here can consume the whole staggered DirectPlay handoff.
// Only a complete, fresh negative snapshot may skip the identity query.
type windowsLister struct {
	absent  func(string) bool
	details ProcessLister
}

func NewProcessLister() ProcessLister {
	return windowsLister{absent: processAbsent, details: powershellLister{}}
}

func processAbsent(name string) bool {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(snapshot)
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if syscall.Process32First(snapshot, &entry) != nil {
		return false
	}
	for {
		if strings.EqualFold(syscall.UTF16ToString(entry.ExeFile[:]), name) {
			return false
		}
		if err := syscall.Process32Next(snapshot, &entry); err != nil {
			return err == syscall.ERROR_NO_MORE_FILES
		}
	}
}

func (l windowsLister) Running(ctx context.Context) ([]Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if l.absent("worms2.exe") {
		return nil, ctx.Err()
	}
	return l.details.Running(ctx)
}

func (powershellLister) Running(ctx context.Context) ([]Process, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// The system PowerShell, not one that might be first on a search path.
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, exe, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", query)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	output, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok && len(bytes.TrimSpace(exit.Stderr)) > 0 {
			return nil, fmt.Errorf("PowerShell: %v: %s", err, shorten(string(bytes.TrimSpace(exit.Stderr))))
		}
		return nil, fmt.Errorf("PowerShell: %w", err)
	}
	return parseProcesses(output)
}
