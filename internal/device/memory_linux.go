//go:build linux

package device

import (
	"math"
	"os"
	"strconv"
	"strings"
)

// MemoryMB is the system's memory in MiB: MemTotal from /proc/meminfo, or 0 when it can't be read.
func MemoryMB() int {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if fields := strings.Fields(line); len(fields) >= 2 && fields[0] == "MemTotal:" {
			if kilobytes, err := strconv.ParseFloat(fields[1], 64); err == nil {
				return int(math.Round(kilobytes / 1024))
			}
		}
	}
	return 0
}
