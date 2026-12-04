//go:build windows

package main

import (
	"errors"
	"syscall"
	"unsafe"
)

func serviceRights(_, _ string) error {
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return err
	}
	defer func() { _ = token.Close() }()
	// A UAC-filtered administrator still owns an administrator account. Only an ordinary,
	// unsplit token may run tasks; serve separately checks TokenElevation itself.
	var kind, size uint32
	const tokenElevationType = 18
	info := (*byte)(unsafe.Pointer(&kind)) // #nosec G103 -- TokenElevationType writes one DWORD to this local.
	if err := syscall.GetTokenInformation(token, tokenElevationType, info, uint32(unsafe.Sizeof(kind)), &size); err != nil {
		return err
	}
	if kind != 1 {
		return errors.New("tasks require a standard local service account without administrator membership")
	}
	return nil
}
