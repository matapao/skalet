//go:build !darwin && !linux

package device

// MemoryMB is unknown here (0).
func MemoryMB() int { return 0 }
