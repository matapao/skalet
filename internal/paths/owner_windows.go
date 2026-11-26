//go:build windows

package paths

import "os"

// ownedByMe: Windows has no uid, and its per-user folders are private by their ACLs.
func ownedByMe(os.FileInfo) bool { return true }
