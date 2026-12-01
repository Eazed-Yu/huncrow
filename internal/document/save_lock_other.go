//go:build !darwin && !linux && !windows

package document

import (
	"errors"
	"os"
)

func lockSaveDirectory(dir *os.File) (func() error, error) {
	return nil, &os.PathError{Op: "lock save directory", Path: dir.Name(), Err: errors.ErrUnsupported}
}
