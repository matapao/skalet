//go:build unix

package main

import (
	"errors"
	"os"
	"runtime"
	"strconv"
)

func serviceRights(uid, gid string) error {
	refused := errors.New("tasks require the dedicated non-administrator service user and group")
	if os.Geteuid() == 0 || os.Getuid() != os.Geteuid() || strconv.Itoa(os.Geteuid()) != uid || strconv.Itoa(os.Getegid()) != gid || adminGroup(gid) {
		return refused
	}
	groups, err := os.Getgroups()
	if err != nil {
		return err
	}
	for _, group := range groups {
		id := strconv.Itoa(group)
		if adminGroup(id) || (runtime.GOOS == "linux" && id != gid) {
			return refused
		}
	}
	return nil
}
