package main

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"

	"skalet.app/skalet/internal/system"
)

// The OS account database selects the task home. A launcher flag, browser, app or environment variable cannot set it.
var serviceHome = func(l system.Layout, uid string) (string, error) {
	name := l.User
	if runtime.GOOS == "windows" {
		host, err := os.Hostname()
		if err != nil {
			return "", err
		}
		name = host + "\\" + name
	}
	expected, gid, err := idsOf(name)
	if err != nil || expected == "" || expected != uid || expected == "0" {
		return "", errors.New("the process identity does not match the local Skalet service account")
	}
	if err := serviceRights(uid, gid); err != nil {
		return "", err
	}
	home, err := homeOf(name)
	if err != nil || !filepath.IsAbs(home) || filepath.Dir(home) == home {
		return "", errors.New("the Skalet service account has no verified home directory")
	}
	if l.Home != "" && filepath.Clean(home) != l.Home {
		return "", fmt.Errorf("the Skalet service home must be %s", l.Home)
	}
	return filepath.Clean(home), nil
}

func adminGroup(gid string) bool {
	if gid == "0" || (runtime.GOOS == "darwin" && gid == "80") {
		return true
	}
	group, err := user.LookupGroupId(gid)
	if err != nil {
		return false
	}
	switch strings.ToLower(group.Name) {
	case "admin", "wheel", "sudo", "root":
		return true
	}
	return false
}
