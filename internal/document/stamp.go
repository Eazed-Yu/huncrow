package document

import (
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
)

// Stamp describes the file on disk. Sum is the SHA-256 of its original bytes,
// or zero if Load returned TooLarge, Video, or Audio.
type Stamp struct {
	Size            int64
	ModTime         time.Time
	Sum             [32]byte
	WorkspaceTarget string // Resolved relative workspace target for a scoped file.
	lossy           bool   // The buffer associated with this stamp lost source characters.
}

// State describes how a file on disk compares with its previous stamp.
type State uint8

const (
	Unchanged State = iota
	Modified
	Deleted
)

// Check compares the current file with a previous stamp.
func Check(path string, s Stamp) (State, error) {
	info, err := regularFileInfo(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Deleted, nil
	}
	if err != nil {
		return Unchanged, err
	}
	if s.Sum == ([32]byte{}) {
		if metadataMatches(info, s) {
			return Unchanged, nil
		}
		return Modified, nil
	}
	if info.Size() != s.Size {
		return Modified, nil
	}
	if s.Size > defaultReadOnlyOver && info.ModTime().Equal(s.ModTime) {
		return Unchanged, nil
	}
	current, err := statContents(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Deleted, nil
	}
	if err != nil {
		return Unchanged, err
	}
	if current.Size != s.Size || current.Sum != s.Sum {
		return Modified, nil
	}
	return Unchanged, nil
}

// Stat computes the current stamp of a regular file.
func Stat(path string) (Stamp, error) {
	if _, err := regularFileInfo(path); err != nil {
		return Stamp{}, err
	}
	return statContents(path)
}

func regularFileInfo(path string) (fs.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "stat", Path: path, Err: ErrNotText}
	}
	return info, nil
}

func metadataStamp(info fs.FileInfo) Stamp {
	return Stamp{Size: info.Size(), ModTime: info.ModTime()}
}

func metadataMatches(info fs.FileInfo, stamp Stamp) bool {
	return info.Size() == stamp.Size && info.ModTime().Equal(stamp.ModTime)
}

func statContents(path string) (_ Stamp, err error) {
	file, err := os.Open(path)
	if err != nil {
		return Stamp{}, err
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return Stamp{}, err
	}
	if !info.Mode().IsRegular() {
		return Stamp{}, &fs.PathError{Op: "open", Path: path, Err: ErrNotText}
	}
	return stampContents(file, info)
}

func stampContents(file *os.File, info fs.FileInfo) (Stamp, error) {
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return Stamp{}, err
	}
	s := metadataStamp(info)
	s.Size = size
	s.Sum = [32]byte(hash.Sum(nil))
	return s, nil
}
