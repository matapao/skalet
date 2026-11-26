//go:build windows

package harness

import (
	"context"
	"os/exec"
	"strconv"
	"syscall"
)

// groupOf starts a harness's program in a process group of its own.
func groupOf(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// killGroup ends a harness's program and everything it started.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	pid := strconv.Itoa(cmd.Process.Pid)
	// #nosec G204 -- Windows' own program, and the process id of the harness's program
	_ = exec.CommandContext(context.Background(), "taskkill", "/pid", pid, "/T", "/F").Run()
	_ = cmd.Process.Kill()
}
