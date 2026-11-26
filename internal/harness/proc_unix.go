//go:build !windows

package harness

import (
	"os/exec"
	"syscall"
)

// groupOf starts a harness's program in a process group of its own, so ending it ends what it started too.
func groupOf(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// killGroup ends a harness's program and everything it started.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
