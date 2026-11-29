//go:build unix

package device

import "os"

// Privileged says why this process has the system's own rights, or "" when it has a user's: here, running as root
// (its effective user is 0), with or without sudo.
func Privileged() string {
	if os.Geteuid() == 0 {
		return "root (its effective user is 0)"
	}
	return ""
}
