package handoff

import (
	"os/exec"
	"syscall"
)

func hideGit(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
