package roundpc

import (
	"os/exec"
	"syscall"
)

func hideGenerator(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
