//go:build windows

package apps

import (
	"context"
	"os/exec"
	"strconv"
	"syscall"
)

func groupOf(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// terminate: a Windows service ends when its stdin closes, which stop has done already.
func terminate(*exec.Cmd) {}

// kill ends the process and everything it started.
func kill(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	pid := strconv.Itoa(cmd.Process.Pid)
	// #nosec G204 -- Windows' own program, and the app's process id
	_ = exec.CommandContext(context.Background(), "taskkill", "/pid", pid, "/T", "/F").Run()
	_ = cmd.Process.Kill()
}
