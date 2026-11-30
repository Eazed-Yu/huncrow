package fsutil

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func replaceFile(source, destination string) error {
	const retries = 10
	for attempt := 0; ; attempt++ {
		err := os.Rename(source, destination)
		if attempt == retries || !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}
