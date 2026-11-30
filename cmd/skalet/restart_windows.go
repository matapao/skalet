//go:build windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// detachedProcess is Windows' DETACHED_PROCESS: the new Skalet has no console of this one's, which ends.
const detachedProcess = 0x00000008

// restartSelf starts Skalet again from its own program, with the same arguments and environment, as a process of its
// own, and this one ends: Windows has no exec. Everything this Skalet opened is closed by now, the data folder's claim
// with it, so the new one takes it.
func restartSelf() error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- Skalet's own program, as it was started
	cmd := exec.Command(program, os.Args[1:]...) // #nosec G204 G702 -- Skalet's own program, as it was started
	cmd.Env = os.Environ()
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
