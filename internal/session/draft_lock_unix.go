//go:build darwin || linux

package session

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockDraftFile(file *os.File) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return ErrDraftsInUse
	}
	return err
}

func unlockDraftFile(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_UN)
}
