package workspace

import (
	"os"

	"golang.org/x/sys/unix"
)

const renameDirFlags = unix.O_PATH | unix.O_DIRECTORY

func renameAtNoReplace(source *os.File, from string, target *os.File, to string) error {
	return unix.Renameat2(int(source.Fd()), from, int(target.Fd()), to, unix.RENAME_NOREPLACE)
}
