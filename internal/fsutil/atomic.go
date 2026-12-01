package fsutil

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// WriteFileAtomic writes and syncs a temporary file beside path before replacing
// it. If the destination exists, its permission bits take precedence over perm.
func WriteFileAtomic(path string, data []byte, perm fs.FileMode) (err error) {
	absolute, err := uncleanAbs(path)
	if err != nil {
		return err
	}
	mode := perm.Perm()
	info, err := os.Stat(absolute)
	if err == nil {
		mode = info.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	dir, _ := filepath.Split(absolute)
	temp, err := os.CreateTemp(dir, ".fsutil-write-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			if removeErr := os.Remove(temp.Name()); removeErr != nil {
				err = errors.Join(err, removeErr)
			}
		}
	}()

	if err := writeAndSync(temp, data, mode); err != nil {
		return err
	}
	return replaceFile(temp.Name(), absolute)
}

func writeAndSync(file *os.File, data []byte, perm fs.FileMode) (err error) {
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Chmod(perm); err != nil {
		return err
	}
	return file.Sync()
}

func isRetryableWindowsRenameError(err error) bool {
	const (
		windowsErrorAccessDenied     syscall.Errno = 5
		windowsErrorSharingViolation syscall.Errno = 32
		windowsErrorLockViolation    syscall.Errno = 33
	)
	return errors.Is(err, windowsErrorAccessDenied) ||
		errors.Is(err, windowsErrorSharingViolation) ||
		errors.Is(err, windowsErrorLockViolation)
}
