//go:build !unix && !windows

package device

// Privileged is "" where the system has no users of its own to tell apart.
func Privileged() string { return "" }
