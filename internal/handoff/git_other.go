//go:build !windows

package handoff

import "os/exec"

func hideGit(*exec.Cmd) {}
