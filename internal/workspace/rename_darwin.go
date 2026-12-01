package workspace

import (
	"os"

	"golang.org/x/sys/unix"
)

const renameDirFlags = unix.O_RDONLY | unix.O_DIRECTORY

func renameAtNoReplace(source *os.File, from string, target *os.File, to string) error {
	return unix.RenameatxNp(int(source.Fd()), from, int(target.Fd()), to, unix.RENAME_EXCL)
}
