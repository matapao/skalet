//go:build unix

package resource

import "syscall"

// Opening a raced-in FIFO must not strand a serving goroutine.
const nonblock = syscall.O_NONBLOCK
