package system

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// journalctl is where Linux distributions keep systemd's journalctl: the first that exists is the one run.
var journalctl = []string{"/usr/bin/journalctl", "/bin/journalctl"}

// ServiceLog is where Skalet's service's log is, as each system keeps a service's: on macOS the file launchd writes
// (Layout.Log), to read; on Linux systemd's journal, which command shows, by journalctl's absolute path: its last
// lines, and with follow what the service says next. journalctl shows it to those the system lets read it, and says
// so to anyone else. exists says whether a path is there. Windows' Task Scheduler keeps nothing a task says.
func ServiceLog(l Layout, exists func(string) bool, lines int, follow bool) (file string, command []string, err error) {
	switch {
	case l.Log != "":
		return l.Log, nil, nil
	case l.OS == "windows":
		return "", nil, errors.New("on Windows, Skalet's service keeps no log: Task Scheduler keeps nothing its " +
			"tasks say")
	}
	for _, program := range journalctl {
		if exists(program) {
			command = []string{program, "--unit", unitName, "--no-pager", "--lines", strconv.Itoa(lines)}
			if follow {
				command = append(command, "--follow")
			}
			return "", command, nil
		}
	}
	return "", nil, fmt.Errorf("this system has no journalctl (looked in %s), which shows systemd's journal, where "+
		"Skalet's service's log is", strings.Join(journalctl, ", "))
}
