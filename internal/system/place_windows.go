//go:build windows

package system

import "io/fs"

// ownerOf says no owner on Windows: a folder there takes its rights from the folder above it, and the installing
// person writes in their own.
func ownerOf(fs.FileInfo) (int, bool) { return 0, false }
