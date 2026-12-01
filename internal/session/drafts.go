package session

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Licoy/huncrow/internal/document"
)

const draftVersion = 1

// ErrStaleDrafts means that the sequence has already been superseded or saved.
var ErrStaleDrafts = errors.New("session: stale draft snapshot")

// Draft is a dirty buffer, including the last known version of its original file.
type Draft struct {
	External      bool              `json:"external,omitempty"`
	Path          string            `json:"path"`
	Text          string            `json:"text"`
	Encoding      document.Encoding `json:"encoding"`
	EOL           document.EOL      `json:"eol"`
	Stamp         document.Stamp    `json:"stamp"`
	SavedEncoding document.Encoding `json:"savedEncoding,omitempty"`
	SavedEOL      document.EOL      `json:"savedEol,omitempty"`
}

// DraftSnapshot holds all dirty buffers for a workspace. The caller owns Drafts
// and must keep it immutable during SaveDrafts.
type DraftSnapshot struct {
	Sequence uint64  `json:"sequence"`
	Drafts   []Draft `json:"drafts"`
}

type draftFile struct {
	Version int    `json:"version"`
	Root    string `json:"root"`
	DraftSnapshot
}

// ponytail: serialize writes across roots in this process. Each workspace has a
// single snapshot owner across processes, including when allocating sequences.
var draftWrites sync.Mutex

// LoadDrafts loads a workspace's last committed snapshot without opening any
// of its original files. An uninitialized workspace has sequence zero.
func LoadDrafts(dir, root string) (DraftSnapshot, error) {
	path, err := draftFilePath(dir, root)
	if err != nil {
		return DraftSnapshot{}, err
	}
	return readDrafts(path, filepath.Clean(root))
}

// SaveDrafts atomically replaces a workspace's draft snapshot. A higher
// sequence is required, including for an empty snapshot that clears all drafts.
// If writing fails, the prior snapshot and sequence are preserved.
func SaveDrafts(dir, root string, snapshot DraftSnapshot) error {
	path, err := draftFilePath(dir, root)
	if err != nil {
		return err
	}
	if err := validateDrafts(snapshot.Drafts); err != nil {
		return err
	}
	root = filepath.Clean(root)
	draftWrites.Lock()
	defer draftWrites.Unlock()
	current, err := readDrafts(path, root)
	if err != nil {
		return err
	}
	if snapshot.Sequence <= current.Sequence {
		return fmt.Errorf("%w: have %d, received %d", ErrStaleDrafts, current.Sequence, snapshot.Sequence)
	}
	return writeJSON(path, draftFile{Version: draftVersion, Root: root, DraftSnapshot: snapshot})
}

func draftFilePath(dir, root string) (string, error) {
	if dir == "" || !validDraftPath(root) {
		return "", errors.New("session: drafts require a state directory and an absolute workspace root")
	}
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	return filepath.Join(dir, "drafts", fmt.Sprintf("%x.json", sum)), nil
}

func readDrafts(path, root string) (DraftSnapshot, error) {
	if err := checkPrivateDraftPath(filepath.Dir(path), true); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return DraftSnapshot{}, nil
		}
		return DraftSnapshot{}, err
	}
	if err := checkPrivateDraftPath(path, false); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return DraftSnapshot{}, nil
		}
		return DraftSnapshot{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return DraftSnapshot{}, err
	}
	var file draftFile
	if err := json.Unmarshal(data, &file); err != nil {
		return DraftSnapshot{}, fmt.Errorf("%w: %s: %w", ErrCorrupt, path, err)
	}
	if file.Version != draftVersion || file.Root != root || file.Sequence == 0 {
		return DraftSnapshot{}, fmt.Errorf("%w: invalid draft header in %s", ErrCorrupt, path)
	}
	if err := validateDrafts(file.Drafts); err != nil {
		return DraftSnapshot{}, fmt.Errorf("%w: %s: %w", ErrCorrupt, path, err)
	}
	return file.DraftSnapshot, nil
}

func checkPrivateDraftPath(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	mode := info.Mode()
	if (directory && !mode.IsDir()) || (!directory && !mode.IsRegular()) ||
		(runtime.GOOS != "windows" && mode.Perm()&0o077 != 0) {
		return fmt.Errorf("session: draft path is not private: %s", path)
	}
	return nil
}

func validateDrafts(drafts []Draft) error {
	seen := make(map[string]bool, len(drafts))
	for _, d := range drafts {
		if !validDraftPath(d.Path) || filepath.Clean(d.Path) != d.Path || !utf8.ValidString(d.Text) || seen[d.Path] {
			return fmt.Errorf("session: invalid or duplicate draft for %q", d.Path)
		}
		seen[d.Path] = true
	}
	return nil
}

func validDraftPath(path string) bool {
	return filepath.IsAbs(path) && utf8.ValidString(path) && !strings.ContainsRune(path, 0)
}
