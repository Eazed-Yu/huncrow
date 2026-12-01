//go:build darwin || linux

package cli

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

const detachedEnv = "HUNCROW_CLI_DETACHED"

// ShouldDetach reports whether the application was launched from a terminal.
func ShouldDetach(getenv func(string) string, dev bool) bool {
	if dev || getenv(detachedEnv) != "" {
		return false
	}
	for _, fd := range [...]int{unix.Stdin, unix.Stdout, unix.Stderr} {
		if _, err := unix.IoctlGetTermios(fd, termiosRequest); err == nil {
			return true
		}
	}
	return false
}

// Detach starts the executable in a new session and releases the process handle.
func Detach(exe string, args []string) error {
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), detachedEnv+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// Empty Dir and nil standard streams inherit the cwd and use the null device.
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
