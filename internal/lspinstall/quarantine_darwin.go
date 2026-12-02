package lspinstall

import (
	"errors"
	"io/fs"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const quarantineAttribute = "com.apple.quarantine"

func removeQuarantine(root string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			err = unix.Lremovexattr(path, quarantineAttribute)
		} else {
			err = unix.Removexattr(path, quarantineAttribute)
		}
		if errors.Is(err, unix.ENOATTR) {
			return nil
		}
		return err
	})
}
