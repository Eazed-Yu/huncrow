// Package workspace provides file operations scoped to a workspace directory.
package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/Licoy/huncrow/internal/fsutil"
	"github.com/Licoy/huncrow/internal/recovery"
)

var (
	ErrOutsideWorkspace       = errors.New("workspace: path is outside the workspace")
	ErrExists           error = existsError{}
	ErrIntoSelf               = errors.New("workspace: cannot move or copy a directory into itself")
	ErrWatchLimit             = errors.New("workspace: too many entries to watch")
)

type existsError struct{}

func (existsError) Error() string { return "workspace: already exists" }
func (existsError) Unwrap() error { return fs.ErrExist }

// Entry describes a directory entry. For a symbolic link, IsDir describes
// its target and Size and ModTime describe the link itself.
type Entry struct {
	Name      string
	Path      string
	IsDir     bool
	IsSymlink bool
	Outside   bool // The symlink resolves outside the workspace.
	Size      int64
	ModTime   time.Time
}

// Trasher moves a path to the platform's trash.
type Trasher interface {
	Trash(path string) error
}

// Options configures a workspace.
type Options struct {
	Exclude    []string
	Trasher    Trasher
	Quarantine recovery.QuarantineFunc
	Watcher    WatchFunc
}

// Workspace represents an existing directory. Its methods are safe for
// concurrent use.
type Workspace struct {
	root       string
	info       fs.FileInfo
	globs      []excludeGlob
	trasher    Trasher
	quarantine recovery.QuarantineFunc
	watcher    WatchFunc

	mu    sync.RWMutex
	watch watchState
}

// Open initializes a workspace rooted at an existing directory.
func Open(root string, o Options) (*Workspace, error) {
	if invalidWindowsPath(root) {
		return nil, outsidePath(root)
	}
	absolute, err := fsutil.Abs(root)
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, err
	}
	if invalidWindowsPath(resolved) {
		return nil, outsidePath(resolved)
	}
	info, err := statWorkspaceRoot(resolved)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, &fs.PathError{Op: "open workspace", Path: resolved, Err: syscall.ENOTDIR}
	}
	globs, err := compileExcludes(o.Exclude)
	if err != nil {
		return nil, err
	}
	quarantine := o.Quarantine
	if quarantine == nil && recovery.Enabled {
		quarantine = recovery.Quarantine
	}
	return &Workspace{root: resolved, info: info, globs: globs, trasher: o.Trasher,
		quarantine: quarantine, watcher: o.Watcher}, nil
}

func statWorkspaceRoot(path string) (fs.FileInfo, error) {
	if runtime.GOOS != "windows" {
		return os.Stat(path)
	}
	// Windows os.Stat can defer reading the file ID until os.SameFile.
	// Read it from the open handle now so replacing the path cannot change it.
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	return info, errors.Join(err, file.Close())
}

// Root returns the resolved absolute workspace root.
func (w *Workspace) Root() string { return w.root }

func (w *Workspace) openRoot() (*os.Root, error) {
	files, err := os.OpenRoot(w.root)
	if err != nil {
		return nil, err
	}
	info, err := files.Stat(".")
	if err == nil && !os.SameFile(w.info, info) {
		err = outsidePath(w.root)
	}
	if err != nil {
		return nil, errors.Join(err, files.Close())
	}
	return files, nil
}

// List returns the visible entries in a directory, sorted with directories first.
func (w *Workspace) List(dir string) ([]Entry, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	entryRel, err := w.fileRelative(dir)
	if err != nil {
		return nil, err
	}
	entryRel = filepath.Clean(entryRel)
	files, targetRel, err := w.FileRoot(dir)
	if err != nil {
		return nil, err
	}
	defer files.Close()
	if w.excludedInput(dir, true) || w.excluded(filepath.ToSlash(entryRel), true) || w.excluded(filepath.ToSlash(targetRel), true) {
		if err := requireDirectory(files, targetRel); err != nil {
			return nil, err
		}
		return []Entry{}, nil
	}
	return w.listEntries(files, entryRel, targetRel)
}

func (w *Workspace) listEntries(files *os.Root, entryRel, targetRel string) ([]Entry, error) {
	entries, err := fs.ReadDir(files.FS(), filepath.ToSlash(targetRel))
	if err != nil {
		return nil, err
	}
	result := make([]Entry, 0, len(entries))
	for _, child := range entries {
		name := child.Name()
		if w.excludedChild(entryRel, targetRel, name, child.IsDir()) {
			continue
		}
		entry, err := w.listEntry(files, entryRel, targetRel, name)
		if err != nil {
			return nil, err
		}
		if !entry.IsSymlink || !entry.IsDir || !w.excludedChild(entryRel, targetRel, name, true) {
			result = append(result, entry)
		}
	}
	slices.SortFunc(result, compareEntries)
	return result, nil
}

func (w *Workspace) listEntry(files *os.Root, entryRel, targetRel, name string) (Entry, error) {
	rel := filepath.Join(targetRel, name)
	info, err := files.Lstat(rel)
	if err != nil {
		return Entry{}, err
	}
	entry := Entry{
		Name: name, Path: filepath.Join(w.root, entryRel, name),
		IsDir: info.IsDir(), IsSymlink: info.Mode()&fs.ModeSymlink != 0,
		Size: info.Size(), ModTime: info.ModTime(),
	}
	if entry.IsSymlink {
		target, err := w.resolveFile(files, rel)
		if err == nil {
			var targetInfo fs.FileInfo
			targetInfo, err = files.Stat(target)
			if err == nil {
				entry.IsDir = targetInfo.IsDir()
			}
		}
		switch {
		case err == nil:
		case errors.Is(err, ErrOutsideWorkspace):
			entry.Outside = true
		case !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR):
			return Entry{}, err
		}
	}
	return entry, nil
}

// CreateFile creates an empty file and any missing parent directories.
func (w *Workspace) CreateFile(path string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	rel, err := w.checkedRelative(path)
	if err != nil {
		return err
	}
	files, err := w.openRoot()
	if err != nil {
		return err
	}
	defer files.Close()
	if err := files.MkdirAll(filepath.Dir(rel), 0o777); err != nil {
		return err
	}
	if err := requireVacant(files, rel); err != nil {
		return err
	}

	file, err := files.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return existingError(err)
	}
	return file.Close()
}

// CreateDir creates a directory and any missing parents.
func (w *Workspace) CreateDir(path string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	rel, err := w.checkedRelative(path)
	if err != nil {
		return err
	}
	files, err := w.openRoot()
	if err != nil {
		return err
	}
	defer files.Close()
	if err := files.MkdirAll(filepath.Dir(rel), 0o777); err != nil {
		return err
	}
	if err := requireVacant(files, rel); err != nil {
		return err
	}
	return existingError(files.Mkdir(rel, 0o777))
}

// Trash moves each valid path to Windows recovery or the configured trasher.
func (w *Workspace) Trash(paths []string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	var errs []error
	var recoveryDir string
	for _, path := range paths {
		item, err := w.trashOne(path)
		if item.ID != "" {
			recoveryDir = filepath.Dir(filepath.Dir(item.Payload))
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("trash %q: %w", path, err))
		}
	}
	if len(errs) > 0 && recoveryDir != "" {
		errs = append(errs, fmt.Errorf("workspace: moved entries are recoverable in %s", recoveryDir))
	}
	return errors.Join(errs...)
}

func (w *Workspace) trashOne(path string) (_ recovery.Item, err error) {
	rel, err := w.checkedRelative(path)
	if err != nil {
		return recovery.Item{}, err
	}
	if w.quarantine == nil && w.trasher == nil {
		return recovery.Item{}, errors.New("workspace: trash is unavailable")
	}
	files, err := w.openRoot()
	if err != nil {
		return recovery.Item{}, err
	}
	info, statErr := files.Lstat(rel)
	if w.quarantine != nil {
		defer func() { err = errors.Join(err, files.Close()) }()
		if statErr != nil {
			return recovery.Item{}, statErr
		}
		return w.quarantine(files, rel, info)
	}
	if err := errors.Join(statErr, files.Close()); err != nil {
		return recovery.Item{}, err
	}
	return recovery.Item{}, w.trasher.Trash(filepath.Join(w.root, rel))
}

func existingError(err error) error {
	if errors.Is(err, fs.ErrExist) {
		return ErrExists
	}
	return err
}
