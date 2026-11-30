//go:build unix

package system

import (
	"io/fs"
	"syscall"
)

// ownerOf is the user that owns a file, as the system says it.
func ownerOf(info fs.FileInfo) (int, bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(stat.Uid), true
}
