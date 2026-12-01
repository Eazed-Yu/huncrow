//go:build unix

package fsutil

import "syscall"

const nonblockingOpen = syscall.O_NONBLOCK
