package fsutil

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

var ErrNotRegular = errors.New("fsutil: not a regular file")

// OpenRegular opens a regular file inside root and verifies the open handle.
func OpenRegular(root *os.Root, name string) (*os.File, fs.FileInfo, error) {
	return openRegular(root, name, os.O_RDONLY)
}

// OpenRegularForWrite checks the current file's write access without changing it.
func OpenRegularForWrite(root *os.Root, name string) (*os.File, fs.FileInfo, error) {
	return openRegular(root, name, os.O_WRONLY)
}

func openRegular(root *os.Root, name string, flags int) (*os.File, fs.FileInfo, error) {
	info, err := root.Stat(name)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%w: %s", ErrNotRegular, name)
	}
	file, err := root.OpenFile(name, flags|nonblockingOpen, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err = file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%w: %s", ErrNotRegular, name)
	}
	if err != nil {
		return nil, nil, errors.Join(err, file.Close())
	}
	return file, info, nil
}
