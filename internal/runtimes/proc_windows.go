//go:build windows

package runtimes

import (
	"context"
	"os/exec"
	"strconv"
	"syscall"
)

// groupOf starts a runtime's program in a process group of its own.
func groupOf(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// killGroup ends a runtime's program and everything it started.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	pid := strconv.Itoa(cmd.Process.Pid)
	// #nosec G204 -- Windows' own program, and the process id of the runtime's program
	_ = exec.CommandContext(context.Background(), "taskkill", "/pid", pid, "/T", "/F").Run()
	_ = cmd.Process.Kill()
}
