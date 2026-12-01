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
	SourceEncoding    Encoding // Encoding used to read the existing buffer, if known.
}

// Save writes encoded text atomically. A zero expected stamp requests a new
// file unless Force is set. Existing-file commits are serialized within this
// process, with an optimistic check for changes from other processes.
func Save(path, text string, enc Encoding, eol EOL, expect Stamp, o SaveOptions) (Stamp, error) {
	if expect.lossy {
		return Stamp{}, ErrLossy
	}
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
	create := !o.Force && expect == (Stamp{})
	destination, err := resolveSavePath(path, create)
	if err != nil {
		return Stamp{}, err
	}
	info, err := fsutil.WriteFileAtomicChecked(destination, data, fsutil.AtomicWriteOptions{
		Perm: 0o600, NoReplace: create,
		BeforeCommit: func() error {
			current, err := resolveSavePath(path, create)
			if errors.Is(err, fs.ErrNotExist) {
				return ErrConflict
			}
			if err != nil {
				return err
			}
			if current != destination {
				return ErrConflict
			}
			if create {
				return nil
			}
			return checkSave(destination, expect, enc, o)
		},
	})
	if errors.Is(err, fsutil.ErrDestinationChanged) || errors.Is(err, fs.ErrExist) {
		return Stamp{}, errors.Join(ErrConflict, err)
	}
	if err != nil {
		return Stamp{}, err
	}
	return Stamp{Size: int64(len(data)), ModTime: info.ModTime(), Sum: sha256.Sum256(data)}, nil
}

func resolveSavePath(path string, create bool) (string, error) {
	if !create {
		return resolveSaveTarget(path)
	}
	destination, err := resolveSaveParent(path)
	if err != nil {
		return "", err
	}
	_, err = os.Lstat(destination)
	if err == nil {
		return "", ErrConflict
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return destination, nil
}

func checkSave(destination string, expect Stamp, enc Encoding, o SaveOptions) error {
	raw, info, err := readDocument(destination, defaultReadOnlyOver)
	if errors.Is(err, fs.ErrNotExist) {
		if o.Force {
			return nil
		}
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if info.Size() > defaultReadOnlyOver || int64(len(raw)) > defaultReadOnlyOver {
		return ErrReadOnly
	}
	if !o.Force && (int64(len(raw)) != expect.Size || info.Size() != expect.Size || sha256.Sum256(raw) != expect.Sum) {
		return ErrConflict
	}
	_, _, lossy, err := decodeText(raw, o.SourceEncoding, enc)
	if err != nil {
		return err
	}
	if lossy {
		return ErrLossy
	}
	info, err = regularFileInfo(destination)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	readOnly, err := readOnlyFile(destination, info.Mode())
	if err != nil {
		return err
	}
	if readOnly {
		return &fs.PathError{Op: "save", Path: destination, Err: errors.Join(ErrReadOnly, fs.ErrPermission)}
	}
	return nil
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
