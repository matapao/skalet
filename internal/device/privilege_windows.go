//go:build windows

package device

import (
	"syscall"
	"unsafe"
)

// tokenElevation is TOKEN_INFORMATION_CLASS's TokenElevation: whether a token is an elevated administrator's.
const tokenElevation = 20

// Privileged says why this process has the system's own rights, or "" when it has a user's: here, an elevated token,
// an administrator's run as administrator. A token it can't read counts as one it can't trust.
func Privileged() string {
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return "a process whose rights can't be read (" + err.Error() + ")"
	}
	defer func() { _ = token.Close() }()
	var elevated, size uint32
	// TOKEN_ELEVATION is one DWORD, read into elevated as GetTokenInformation writes it.
	info := (*byte)(unsafe.Pointer(&elevated)) // #nosec G103 -- the Windows API's own out parameter, one uint32
	if err := syscall.GetTokenInformation(token, tokenElevation, info, uint32(unsafe.Sizeof(elevated)), &size); err != nil {
		return "a process whose rights can't be read (" + err.Error() + ")"
	}
	if elevated != 0 {
		return "an administrator (an elevated process)"
	}
	return ""
}
