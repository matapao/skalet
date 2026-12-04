//go:build !windows

package tasksandbox

import (
	"context"
	"errors"
	"os"
	"syscall"
)

func checkWorkspaceDir(_ context.Context, path, mode string) error {
	if mode == "create" {
		if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	mask := os.FileMode(0077)
	if mode == "parent" {
		mask = 0022
	}
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || !st.IsDir() || int(stat.Uid) != os.Geteuid() || st.Mode().Perm()&mask != 0 {
		return errors.New("task workspace requires a directory private to the service account")
	}
	return nil
}
