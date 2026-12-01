package fsutil

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func clearStageACL(file *os.File) error {
	err := unix.Fremovexattr(int(file.Fd()), "system.posix_acl_access")
	if errors.Is(err, unix.ENODATA) || errors.Is(err, unix.EOPNOTSUPP) {
		return nil
	}
	return err
}

func atomicMetadataVersion(_ *os.File, info fs.FileInfo) ([2]int64, error) {
	ct := info.Sys().(*syscall.Stat_t).Ctim
	return [2]int64{int64(ct.Sec), int64(ct.Nsec)}, nil
}

func copyStageMetadata(file, original *os.File) error {
	stage, source := int(file.Fd()), int(original.Fd())
	originalNames, err := listFileAttrs(source)
	if err != nil {
		return err
	}
	stageNames, err := listFileAttrs(stage)
	if err != nil {
		return err
	}
	for name := range stageNames {
		if !originalNames[name] {
			if err := unix.Fremovexattr(stage, name); err != nil {
				return fmt.Errorf("remove attribute %q: %w", name, err)
			}
		}
	}
	for name := range originalNames {
		if err := copyFileAttr(stage, source, name, stageNames[name]); err != nil {
			return fmt.Errorf("copy attribute %q: %w", name, err)
		}
	}
	return nil
}

func listFileAttrs(fd int) (map[string]bool, error) {
	size, err := unix.Flistxattr(fd, nil)
	if errors.Is(err, unix.EOPNOTSUPP) || (err == nil && size == 0) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	data := make([]byte, size)
	n, err := unix.Flistxattr(fd, data)
	if err != nil {
		return nil, err
	}
	names := make(map[string]bool)
	for name := range strings.SplitSeq(string(data[:n]), "\x00") {
		if name != "" {
			names[name] = true
		}
	}
	return names, nil
}

func copyFileAttr(stage, source int, name string, hasAttr bool) error {
	data, err := readFileAttr(source, name)
	if err != nil {
		return err
	}
	if hasAttr {
		old, err := readFileAttr(stage, name)
		if err != nil {
			return err
		}
		if bytes.Equal(old, data) {
			return nil
		}
	}
	return unix.Fsetxattr(stage, name, data, 0)
}

func readFileAttr(fd int, name string) ([]byte, error) {
	size, err := unix.Fgetxattr(fd, name, nil)
	if err != nil {
		return nil, err
	}
	// Keep a nonempty buffer so a concurrent change does not turn the read into a size query.
	data := make([]byte, max(size, 1))
	n, err := unix.Fgetxattr(fd, name, data)
	if err != nil {
		return nil, err
	}
	return data[:n], nil
}
