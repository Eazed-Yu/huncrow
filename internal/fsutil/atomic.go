package fsutil

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// WriteFileAtomic writes and syncs a temporary file beside path before replacing
// it. If the destination exists, its permission bits take precedence over perm.
func WriteFileAtomic(path string, data []byte, perm fs.FileMode) (err error) {
	_, err = WriteFileAtomicChecked(path, data, AtomicWriteOptions{Perm: perm})
	return err
}

type AtomicWriteOptions struct {
	Perm         fs.FileMode
	NoReplace    bool
	BeforeCommit func() error // Called after staging, immediately before each publish attempt.
}

// Commit checks and publication share a process-wide lock so aliases on
// case-insensitive and normalizing filesystems cannot split one target.
// Temporary writes and file syncs run outside the lock.
var atomicCommitMu sync.Mutex

// WriteFileAtomicChecked stages and publishes data and returns the staged file
// info. NoReplace publishes only if the destination does not already exist.
func WriteFileAtomicChecked(path string, data []byte, o AtomicWriteOptions) (_ fs.FileInfo, err error) {
	absolute, err := uncleanAbs(path)
	if err != nil {
		return nil, err
	}
	mode := o.Perm.Perm()
	if !o.NoReplace {
		info, err := os.Stat(absolute)
		if err == nil {
			mode = info.Mode().Perm()
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}

	dir, _ := filepath.Split(absolute)
	temp, err := os.CreateTemp(dir, ".fsutil-write-*")
	if err != nil {
		return nil, err
	}
	defer func() {
		if removeErr := os.Remove(temp.Name()); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()

	if err := writeAndSync(temp, data, mode); err != nil {
		return nil, err
	}
	info, err := os.Stat(temp.Name())
	if err != nil {
		return nil, err
	}
	atomicCommitMu.Lock()
	defer atomicCommitMu.Unlock()
	return info, publishFile(temp.Name(), absolute, o)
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
