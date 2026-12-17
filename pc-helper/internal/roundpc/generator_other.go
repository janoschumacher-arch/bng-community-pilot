//go:build !windows

package roundpc

import "os/exec"

func hideGenerator(cmd *exec.Cmd) {}
