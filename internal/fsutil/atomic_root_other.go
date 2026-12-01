//go:build !darwin && !linux && !windows

package fsutil

import (
	"errors"
	"io/fs"
	"os"
)

func writeRootAtomic(_ *os.Root, name string, _ []byte, _ AtomicWriteOptions) (fs.FileInfo, error) {
	return nil, &fs.PathError{Op: "publish rooted file", Path: name, Err: errors.ErrUnsupported}
}
