package device

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// VendorProgram resolves a CLI entry point for execution by the OS. Its implementation
// belongs to the vendor. Discovery does not run a probe or inspect the file contents.
func VendorProgram(candidate string) (string, error) {
	invalid := errors.New("choose a separately installed vendor executable")
	if !filepath.IsAbs(candidate) {
		return "", invalid
	}
	real, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", invalid
	}
	info, err := os.Stat(real) // #nosec G703 -- checks the owner-selected absolute path before use.
	if err != nil || !info.Mode().IsRegular() || info.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		return "", invalid
	}
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(filepath.Ext(real), ".exe") {
			return "", invalid
		}
	} else if info.Mode().Perm()&0111 == 0 {
		return "", invalid
	}
	return real, nil
}
