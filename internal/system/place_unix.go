//go:build unix

package system

import (
	"io/fs"
	"syscall"
)

// Opening a credential must never block on a pipe swapped in before open.
const credentialFlags = syscall.O_NONBLOCK | syscall.O_NOFOLLOW

// ownerOf is the user that owns a file, as the system says it.
func ownerOf(info fs.FileInfo) (int, bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(stat.Uid), true
}
