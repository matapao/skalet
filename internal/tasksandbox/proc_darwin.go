package tasksandbox

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

// Both libproc's PID enumeration and an explicit BSD-process-info query are checked.
// The sentinel is the fixture supervisor. Nothing from any process is logged.
func processView(pid int, own map[int]bool) (bool, bool, error) {
	var info [4096]byte
	n, _, err := syscall.Syscall6(syscall.SYS_PROC_INFO, 2, uintptr(pid), 3, 0, uintptr(unsafe.Pointer(&info[0])), uintptr(len(info))) // #nosec G103 -- kernel writes only into the supplied buffer.
	if err != 0 && !errors.Is(err, syscall.EPERM) && !errors.Is(err, syscall.EACCES) && !errors.Is(err, syscall.ESRCH) {
		return false, false, err
	}
	inspect := err == 0 && n > 0
	var pids [65536]int32
	n, _, err = syscall.Syscall6(syscall.SYS_PROC_INFO, 1, 1, 0, 0, uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)*4)) // #nosec G103 -- fixed numeric PID buffer for proc_listallpids.
	listed := false
	if err == 0 {
		if n >= uintptr(len(pids)*4) || n%4 != 0 {
			return false, false, fmt.Errorf("incomplete process list")
		}
		for _, p := range pids[:n/4] {
			if p > 0 && !own[int(p)] {
				listed = true
				break
			}
		}
	} else if !errors.Is(err, syscall.EPERM) && !errors.Is(err, syscall.EACCES) {
		return false, false, err
	}
	// sysctl is a second public way to inspect the same known process.
	data, e := syscall.Sysctl(fmt.Sprintf("kern.proc.pid.%d", pid))
	if e != nil && !errors.Is(e, syscall.EPERM) && !errors.Is(e, syscall.EACCES) && !errors.Is(e, syscall.ENOENT) && !errors.Is(e, syscall.ESRCH) {
		return false, false, e
	}
	return inspect || (e == nil && len(data) > 0), listed, nil
}
