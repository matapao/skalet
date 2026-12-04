//go:build !windows

package tasksandbox

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

func lockWorkspace(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600) // #nosec G703 G304 -- private service record named by the validated task UUID.
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func processTree(cmd *exec.Cmd) func() {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stop := func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Cancel = stop
	// CommandContext also closes any inherited output pipes after the grace time on cancellation.
	cmd.WaitDelay = 2 * time.Second
	return func() { _ = stop() }
}
