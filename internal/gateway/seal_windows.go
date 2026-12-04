//go:build windows

package gateway

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

// dataBlob follows Windows' DATA_BLOB layout. DPAPI allocates the output with LocalAlloc.
type dataBlob struct {
	size uint32
	data *byte
}

// Use the current account's DPAPI key, compatible with existing gateway records.
func accountCrypt(data []byte, method string) ([]byte, error) {
	root := os.Getenv("SystemRoot")
	if !filepath.IsAbs(root) || len(data) == 0 || uint64(len(data)) > math.MaxUint32 {
		return nil, errors.New("invalid Windows gateway storage input")
	}
	lib, err := syscall.LoadDLL(filepath.Join(root, "System32", "crypt32.dll"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = lib.Release() }()
	proc, err := lib.FindProc(method)
	if err != nil {
		return nil, err
	}
	input := dataBlob{uint32(len(data)), &data[0]}
	var output dataBlob
	const forbidUI = 1
	ok, _, err := proc.Call(uintptr(unsafe.Pointer(&input)), 0, 0, 0, 0, forbidUI, uintptr(unsafe.Pointer(&output)))
	runtime.KeepAlive(data)
	if ok == 0 {
		return nil, err
	}
	defer func() { _, _ = syscall.LocalFree(syscall.Handle(uintptr(unsafe.Pointer(output.data)))) }()
	return bytes.Clone(unsafe.Slice(output.data, output.size)), nil
}
func seal(data []byte) ([]byte, error)   { return accountCrypt(data, "CryptProtectData") }
func unseal(data []byte) ([]byte, error) { return accountCrypt(data, "CryptUnprotectData") }
