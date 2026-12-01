// Package device says what Skalet runs on: its platform as manifests name it, its memory, and a default name for this
// Skalet.
package device

import (
	"os"
	"runtime"
	"strings"
)

// Platform is this system as manifests name it: linux-arm64, darwin-arm64, win32-x64 and so on.
func Platform() string { return platform(runtime.GOOS, runtime.GOARCH) }

func platform(goos, goarch string) string {
	system := map[string]string{"windows": "win32"}[goos]
	if system == "" {
		system = goos
	}
	arch := map[string]string{"amd64": "x64", "386": "ia32"}[goarch]
	if arch == "" {
		arch = goarch
	}
	return system + "-" + arch
}

// DefaultName is "skalet-" and this device's host name, as a discovery name allows: lower case, a to z, 0 to 9 and
// "-", at most 32 characters.
func DefaultName() string {
	host, _ := os.Hostname()
	return nameFor(host)
}

func nameFor(host string) string {
	host, _, _ = strings.Cut(strings.ToLower(host), ".")
	var name strings.Builder
	name.WriteString("skalet")
	dash := true
	for _, r := range host {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			if dash {
				name.WriteByte('-')
			}
			name.WriteRune(r)
			dash = false
		default:
			dash = true
		}
	}
	out := name.String()
	if len(out) > 32 {
		out = out[:32]
	}
	return strings.TrimRight(out, "-")
}
