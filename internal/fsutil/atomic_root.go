package fsutil

import (
	"io/fs"
	"os"
	"path/filepath"
)

// WriteRootAtomic stages and publishes a single entry in an open directory.
// The target leaf is never followed.
func WriteRootAtomic(dir *os.Root, name string, data []byte, o AtomicWriteOptions) (fs.FileInfo, error) {
	if name == "." || !filepath.IsLocal(name) || filepath.Base(name) != name {
		return nil, &fs.PathError{Op: "publish", Path: name, Err: fs.ErrInvalid}
	}
	return writeRootAtomic(dir, name, data, o)
}
