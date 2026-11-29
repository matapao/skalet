//go:build windows

package lock

import "os"

// processAlive reports whether a process can be opened: os.FindProcess fails for one that no longer exists.
func processAlive(pid int) (bool, error) {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false, nil //nolint:nilerr // a process that can't be found is dead
	}
	_ = process.Release()
	return true, nil
}
