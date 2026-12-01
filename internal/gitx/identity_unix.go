//go:build unix

package gitx

import (
	"os"
	"syscall"
)

func directoryID(file *os.File) ([2]uint64, error) {
	info, err := file.Stat()
	if err != nil {
		return [2]uint64{}, err
	}
	stat := info.Sys().(*syscall.Stat_t)
	return [2]uint64{uint64(stat.Dev), uint64(stat.Ino)}, nil
}
