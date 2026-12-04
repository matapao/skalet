package tasksandbox

import (
	"os"
	"os/exec"
	"syscall"
)

func lockWorkspace(path string) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// The stable record is opened with no sharing; Windows releases the lock on last handle close.
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), path), nil
}

// ProcessContainer owns the job of every workload descendant.
func processTree(_ *exec.Cmd) func() { return func() {} }
