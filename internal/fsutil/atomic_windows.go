package fsutil

import (
	"os"
	"time"
)

func replaceFile(source, destination string) error {
	const (
		retryWindow = 1500 * time.Millisecond
		retryDelay  = 50 * time.Millisecond
	)
	deadline := time.Now().Add(retryWindow)
	for {
		err := os.Rename(source, destination)
		if !isRetryableWindowsRenameError(err) {
			return err
		}
		time.Sleep(min(retryDelay, time.Until(deadline)))
		if !time.Now().Before(deadline) {
			return err
		}
	}
}
