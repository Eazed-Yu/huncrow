//go:build !windows

package fsutil

import "os"

func publishFile(source, destination string, o AtomicWriteOptions) error {
	if o.BeforeCommit != nil {
		if err := o.BeforeCommit(); err != nil {
			return err
		}
	}
	if o.NoReplace {
		// Linking publishes the fully synced inode without replacing any entry.
		return os.Link(source, destination)
	}
	return os.Rename(source, destination)
}
