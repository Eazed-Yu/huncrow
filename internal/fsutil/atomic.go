package fsutil

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// WriteFileAtomic writes and syncs a temporary file beside path before replacing
// it. If the destination exists, its access metadata takes precedence over perm.
func WriteFileAtomic(path string, data []byte, perm fs.FileMode) (err error) {
	_, err = WriteFileAtomicChecked(path, data, AtomicWriteOptions{Perm: perm})
	return err
}

type AtomicWriteOptions struct {
	Perm         fs.FileMode
	NoReplace    bool
	BeforeCommit func() error // Called after staging, immediately before each publish attempt.
}

// Metadata capture and publication share a process-wide lock so filesystem
// aliases cannot split one target.
var atomicCommitMu sync.Mutex

var ErrDestinationChanged = errors.New("fsutil: destination changed while staging")

// WriteFileAtomicChecked stages and publishes data and returns the staged file
// info. NoReplace publishes only if the destination does not already exist.
func WriteFileAtomicChecked(path string, data []byte, o AtomicWriteOptions) (_ fs.FileInfo, err error) {
	absolute, err := uncleanAbs(path)
	if err != nil {
		return nil, err
	}
	atomicCommitMu.Lock()
	defer atomicCommitMu.Unlock()

	source, err := openAtomicOriginal(absolute, o.NoReplace)
	if err != nil {
		return nil, err
	}
	return stageAndPublish(absolute, data, o, source)
}

type atomicOriginal struct {
	file    *os.File
	info    fs.FileInfo
	version [2]int64
}

func openAtomicOriginal(path string, noReplace bool) (_ atomicOriginal, err error) {
	if noReplace {
		return atomicOriginal{}, nil
	}
	file, err := openAtomicRegular(path)
	if errors.Is(err, fs.ErrNotExist) {
		return atomicOriginal{}, nil
	}
	if err != nil {
		return atomicOriginal{}, err
	}
	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = &fs.PathError{Op: "replace regular file", Path: path, Err: fs.ErrInvalid}
	}
	if err != nil {
		return atomicOriginal{}, errors.Join(err, file.Close())
	}
	version, err := atomicMetadataVersion(file, info)
	if err != nil {
		return atomicOriginal{}, errors.Join(err, file.Close())
	}
	return atomicOriginal{file, info, version}, nil
}

func stageAndPublish(path string, data []byte, o AtomicWriteOptions, source atomicOriginal) (_ fs.FileInfo, err error) {
	defer func() {
		if source.file != nil {
			err = errors.Join(err, source.file.Close())
		}
	}()
	dir, _ := filepath.Split(path)
	temp, cleanup, err := createAtomicStage(dir, source)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, cleanup()) }()

	if err := writeAndSync(temp, data, o.Perm.Perm(), source); err != nil {
		return nil, err
	}
	info, err := os.Stat(temp.Name())
	if err != nil {
		return nil, err
	}
	if source.file != nil {
		closeErr := source.file.Close()
		source.file = nil
		if closeErr != nil {
			return nil, closeErr
		}
	}

	return info, publishFile(temp.Name(), path, checkedAtomicOptions(path, o, source))
}

func checkedAtomicOptions(path string, o AtomicWriteOptions, original atomicOriginal) AtomicWriteOptions {
	check := o.BeforeCommit
	o.NoReplace = original.info == nil
	o.BeforeCommit = func() (err error) {
		if check != nil {
			if err := check(); err != nil {
				return err
			}
		}
		if original.info == nil {
			return nil
		}
		current, err := openAtomicOriginal(path, false)
		if err != nil {
			return err
		}
		if current.file == nil {
			return ErrDestinationChanged
		}
		defer func() { err = errors.Join(err, current.file.Close()) }()
		if !os.SameFile(original.info, current.info) || original.version != current.version ||
			original.info.Mode() != current.info.Mode() || original.info.Size() != current.info.Size() ||
			!original.info.ModTime().Equal(current.info.ModTime()) {
			return ErrDestinationChanged
		}
		return nil
	}
	return o
}

func writeAndSync(file *os.File, data []byte, perm fs.FileMode, source atomicOriginal) (err error) {
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := finishAtomicMetadata(file, source, perm); err != nil {
		return fmt.Errorf("preserve file metadata: %w", err)
	}
	return file.Sync()
}

func removeAtomicStage(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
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
