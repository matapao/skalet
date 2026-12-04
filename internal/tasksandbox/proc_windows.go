package tasksandbox

import (
	"errors"
	"syscall"
	"unsafe"
)

func processView(pid int, own map[int]bool) (bool, bool, error) {
	h, err := syscall.OpenProcess(0x1000, false, uint32(pid)) // #nosec G115 -- validated live supervisor PID.
	inspect := err == nil
	if inspect {
		_ = syscall.CloseHandle(h)
	} else if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		return false, false, err
	}
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		return inspect, false, nil
	}
	if err != nil {
		return false, false, err
	}
	defer func() { _ = syscall.CloseHandle(snapshot) }()
	var ent syscall.ProcessEntry32
	ent.Size = uint32(unsafe.Sizeof(ent))
	for err = syscall.Process32First(snapshot, &ent); err == nil; err = syscall.Process32Next(snapshot, &ent) {
		if ent.ProcessID > 0 && !own[int(ent.ProcessID)] {
			return inspect, true, nil
		}
	}
	if !errors.Is(err, syscall.ERROR_NO_MORE_FILES) {
		return false, false, err
	}
	return inspect, false, nil
}
