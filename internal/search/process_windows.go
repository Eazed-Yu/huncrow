//go:build windows

package search

import (
	"os/exec"
	"syscall"
)

// hideConsole keeps git from flashing a console window.
func hideConsole(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}
