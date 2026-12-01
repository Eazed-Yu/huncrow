package fsutil

import (
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func publishFile(source, destination string, o AtomicWriteOptions) error {
	const (
		retryWindow = 1500 * time.Millisecond
		retryDelay  = 50 * time.Millisecond
	)
	deadline := time.Now().Add(retryWindow)
	for {
		if o.BeforeCommit != nil {
			if err := o.BeforeCommit(); err != nil {
				return err
			}
		}
		err := moveFile(source, destination, !o.NoReplace)
		if !isRetryableWindowsRenameError(err) {
			return err
		}
		time.Sleep(min(retryDelay, time.Until(deadline)))
		if !time.Now().Before(deadline) {
			return err
		}
	}
}

func moveFile(source, destination string, replace bool) error {
	if replace {
		return os.Rename(source, destination)
	}
	from, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(destination)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(from, to, 0); err != nil {
		return &os.LinkError{Op: "rename", Old: source, New: destination, Err: err}
	}
	return nil
}
