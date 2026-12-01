package gitx

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"
)

type discardFingerprint struct {
	Exists bool        `json:"exists"`
	Mode   fs.FileMode `json:"mode,omitempty"`
	Time   time.Time   `json:"mtime,omitempty"`
	Sum    [32]byte    `json:"sha256"`
	Link   string      `json:"link,omitempty"`
}

func (f discardFingerprint) sameContents(other discardFingerprint) bool {
	return f.Exists == other.Exists && f.Mode == other.Mode && f.Sum == other.Sum && f.Link == other.Link
}

func fingerprintDiscardFile(root *os.Root, name string, expected fs.FileInfo, copyTo io.Writer) (fingerprint discardFingerprint, err error) {
	if expected == nil {
		return fingerprint, nil
	}
	name = filepath.FromSlash(name)
	fingerprint = discardFingerprint{Exists: true, Mode: expected.Mode(), Time: expected.ModTime()}
	if fingerprint.Mode&fs.ModeSymlink != 0 {
		fingerprint.Link, err = root.Readlink(name)
		if err == nil && !utf8.ValidString(fingerprint.Link) {
			err = fmt.Errorf("gitx: discard backup requires a UTF-8 link target: %q", name)
		}
		return fingerprint, err
	}
	source, err := root.Open(name)
	if err != nil {
		return fingerprint, err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	info, err := source.Stat()
	if err != nil {
		return fingerprint, err
	}
	if !sameDiscardFile(info, expected) {
		return fingerprint, fmt.Errorf("gitx: discard path %q changed before reading", name)
	}
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(copyTo, hash), source); err != nil {
		return fingerprint, err
	}
	info, err = source.Stat()
	if err == nil && !sameDiscardFile(info, expected) {
		err = fmt.Errorf("gitx: discard path %q changed while reading", name)
	}
	fingerprint.Sum = [32]byte(hash.Sum(nil))
	return fingerprint, err
}
