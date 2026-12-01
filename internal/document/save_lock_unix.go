//go:build darwin || linux

package document

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockSaveDirectory(dir *os.File) (func() error, error) {
	// The directory inode survives replacement of any document inside it.
	for {
		err := unix.Flock(int(dir.Fd()), unix.LOCK_EX)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return nil, &os.PathError{Op: "lock save directory", Path: dir.Name(), Err: err}
		}
		return func() error { return unix.Flock(int(dir.Fd()), unix.LOCK_UN) }, nil
	}
}
