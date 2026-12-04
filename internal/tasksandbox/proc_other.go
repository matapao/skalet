//go:build !darwin && !windows

package tasksandbox

import "errors"

func processView(int, map[int]bool) (bool, bool, error) {
	return false, false, errors.New("native desktop verification requires macOS or Windows")
}
