//go:build darwin || linux

package activity

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// A link is not followed, and a FIFO is not waited on.
const openFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

func writable(path string) error { return unix.Access(path, unix.W_OK) }
