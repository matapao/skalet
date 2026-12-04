package device

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestVendorProgram(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "vendor.exe")
	// An opaque payload with no signature. Only the OS decides how to launch the vendor's file.
	if err := os.WriteFile(program, []byte("opaque vendor program"), 0700); err != nil { // #nosec G306 -- fixture must be executable.
		t.Fatal(err)
	}
	if _, err := VendorProgram(program); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{dir, "relative", filepath.Join(dir, "missing")} {
		if _, err := VendorProgram(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(program, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := VendorProgram(program); err == nil {
			t.Fatal("accepted a file without execute permission")
		}
	}
}
