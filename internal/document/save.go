package document

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/Licoy/huncrow/internal/fsutil"
)

type SaveOptions struct {
	TrimTrailingSpace bool
	FinalNewline      bool
	Force             bool
}

// Save writes encoded text atomically. A zero expected stamp requests a new
// file. The conflict check is optimistic with respect to other disk writers.
func Save(path, text string, enc Encoding, eol EOL, expect Stamp, o SaveOptions) (Stamp, error) {
	if eol != LF && eol != CRLF {
		return Stamp{}, fmt.Errorf("document: unsupported end of line %q", eol)
	}
	text = PrepareText(text, o)
	if eol == CRLF {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	data, err := encodeText(text, enc)
	if err != nil {
		return Stamp{}, err
	}
	destination, err := saveDestination(path, expect, o.Force)
	if err != nil {
		return Stamp{}, err
	}
	if err := fsutil.WriteFileAtomic(destination, data, 0o644); err != nil {
		return Stamp{}, err
	}
	info, err := regularFileInfo(destination)
	if err != nil {
		return Stamp{}, err
	}
	return Stamp{Size: int64(len(data)), ModTime: info.ModTime(), Sum: sha256.Sum256(data)}, nil
}

func saveDestination(path string, expect Stamp, force bool) (string, error) {
	if !force && expect == (Stamp{}) {
		if _, err := os.Lstat(path); err == nil {
			return "", ErrConflict
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return resolveSaveParent(path)
	}
	destination, err := resolveSaveTarget(path)
	if !force && errors.Is(err, fs.ErrNotExist) {
		return "", ErrConflict
	}
	if err != nil || force {
		return destination, err
	}
	state, err := checkFile(destination, expect, false)
	if err != nil {
		return "", err
	}
	if state != Unchanged {
		return "", ErrConflict
	}
	return destination, nil
}

func resolveSaveParent(path string) (string, error) {
	parent, name := filepath.Split(path)
	if name == "" {
		return "", &fs.PathError{Op: "stat", Path: path, Err: syscall.EINVAL}
	}
	if parent == "" {
		parent = "."
	}
	if filepath.VolumeName(parent) == "" && !os.IsPathSeparator(parent[0]) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		// Resolve any symlink in the working directory before walking "..".
		parent = cwd + string(filepath.Separator) + parent
	}
	parent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	return filepath.Abs(filepath.Join(parent, name))
}

// Resolve parent components before checking each terminal link so a missing
// final target can be created without replacing the link.
func resolveSaveTarget(path string) (string, error) {
	const maxLinks = 40
	for links := 0; links <= maxLinks; links++ {
		destination, err := resolveSaveParent(path)
		if err != nil {
			return "", err
		}
		info, err := os.Lstat(destination)
		if errors.Is(err, fs.ErrNotExist) {
			return destination, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			if !info.Mode().IsRegular() {
				return "", &fs.PathError{Op: "stat", Path: destination, Err: ErrNotText}
			}
			return destination, nil
		}
		target, err := os.Readlink(destination)
		if err != nil {
			return "", err
		}
		path = target
		if filepath.VolumeName(target) != "" {
			continue
		}
		if len(target) > 0 && os.IsPathSeparator(target[0]) {
			path = filepath.VolumeName(destination) + target
		} else {
			// Keep the components as written until EvalSymlinks handles .../link/../.
			parent, _ := filepath.Split(destination)
			path = parent + target
		}
	}
	return "", &fs.PathError{Op: "readlink", Path: path, Err: syscall.ELOOP}
}
