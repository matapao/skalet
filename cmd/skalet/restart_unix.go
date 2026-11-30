//go:build unix

package main

import (
	"os"
	"syscall"
)

// restartSelf starts Skalet again from its own program, in this process: the same PID, so launchd, systemd and the
// desktop app that started it keep it as theirs, and the same arguments and environment. Every file Skalet opened
// closes on exec, the data folder's claim with them.
func restartSelf() error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	// nosemgrep: go.lang.security.audit.dangerous-syscall-exec.dangerous-syscall-exec -- Skalet's own program, as it was started
	return syscall.Exec(program, os.Args, os.Environ()) // #nosec G204 G702 -- Skalet's own program, as it was started
}
