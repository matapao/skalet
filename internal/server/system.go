package server

import (
	"context"
	"os/exec"
	"runtime"

	"skalet.app/skalet/internal/device"
)

// lanAddresses is device.LANAddresses, replaceable in tests.
var lanAddresses = device.LANAddresses

// openBrowser opens Skalet's own loopback address with the system's opener.
func openBrowser(ctx context.Context, target string) {
	opener := []string{"xdg-open"}
	switch runtime.GOOS {
	case "darwin":
		opener = []string{"open"}
	case "windows":
		opener = []string{"rundll32.exe", "url.dll,FileProtocolHandler"}
	}
	// The program is one of the three fixed openers; target is Skalet's own loopback address.
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- fixed openers, Skalet's own address
	_ = exec.CommandContext(context.WithoutCancel(ctx), opener[0], append(opener[1:], target)...).Start() // #nosec G204 -- fixed programs, our own address
}
