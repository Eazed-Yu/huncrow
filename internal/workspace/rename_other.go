//go:build !darwin && !linux && !windows

package workspace

import (
	"errors"
	"os"
)

const renameDirFlags = os.O_RDONLY

func renameAtNoReplace(source *os.File, from string, target *os.File, to string) error {
	return errors.ErrUnsupported
}
