//go:build !windows

package dptransport

import (
	"net"
	"os/exec"
)

func configure(cmd *exec.Cmd) {}

func ownsLocalClient(*net.TCPConn, int) bool { return false }
