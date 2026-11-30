package gitx

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Undo holds the backups from Discard. Copies share the same restoration state.
type Undo struct {
	state *discardUndo
}

type discardUndo struct {
	repo    *Repo
	mu      sync.Mutex
	dir     string
	backups []discardBackup
	trashed []string
}

type discardBackup struct {
	name, file, link string
	mode             fs.FileMode
	missing          bool
	created          fs.FileInfo
}

func (u *discardUndo) backupTargets(ctx context.Context, root *os.Root, targets []discardTarget, backupDir string) (map[string]discardBackup, error) {
	backups := make(map[string]discardBackup)
	for i, target := range targets {
		if !target.tracked {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if u.dir == "" {
			if backupDir == "" {
				return nil, errors.New("gitx: discard backup directory is not configured")
			}
			absolute, err := filepath.Abs(backupDir)
			if err != nil {
				return nil, err
			}
			if err := os.MkdirAll(absolute, 0o700); err != nil {
				return nil, err
			}
			dir, err := os.MkdirTemp(absolute, "huncrow-discard-")
			if err != nil {
				return nil, err
			}
			u.dir = dir
		}
		backup, err := backingFile(root, target, filepath.Join(u.dir, strconv.Itoa(i)))
		if err != nil {
			return nil, err
		}
		backups[target.name] = backup
	}
	return backups, nil
}

func backingFile(root *os.Root, target discardTarget, destination string) (discardBackup, error) {
	backup := discardBackup{name: target.name, missing: target.info == nil}
	if backup.missing {
		return backup, nil
	}
	backup.mode = target.info.Mode()
	name := filepath.FromSlash(target.name)
	if backup.mode&fs.ModeSymlink != 0 {
		var err error
		backup.link, err = root.Readlink(name)
		return backup, err
	}
	backup.file = destination
	return backup, copyDiscardBackup(root, name, target.info, destination)
}

func copyDiscardBackup(root *os.Root, name string, expected fs.FileInfo, destination string) (err error) {
	source, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	if !sameDiscardFile(info, expected) {
		return fmt.Errorf("gitx: discard path %q changed before backup", name)
	}
	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	_, err = io.Copy(file, source)
	return err
}

// Empty reports whether there are any tracked backups left to restore.
// Untracked files can be recovered by the user from the platform trash.
func (u Undo) Empty() bool {
	if u.state == nil {
		return true
	}
	u.state.mu.Lock()
	defer u.state.mu.Unlock()
	return len(u.state.backups) == 0
}

// Restore writes back tracked backups and reports files moved to the system trash.
// If restoring a tracked file fails, another call resumes at that file.
func (u Undo) Restore() error {
	if u.state == nil {
		return nil
	}
	state := u.state
	return state.repo.write(context.Background(), state.restore)
}

func (u *discardUndo) restore() (err error) {
	u.mu.Lock()
	defer u.mu.Unlock()

	if len(u.trashed) > 0 {
		defer func() {
			err = errors.Join(err, fmt.Errorf("gitx: recover these files from the platform trash: %s", strings.Join(u.trashed, ", ")))
		}()
	}
	if len(u.backups) == 0 {
		return u.cleanup()
	}
	root, err := os.OpenRoot(u.repo.root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	for len(u.backups) > 0 {
		backup := u.backups[0]
		info, err := u.repo.discardFile(root, backup.name)
		if err != nil {
			return err
		}
		if err := backup.restore(root, info); err != nil {
			return err
		}
		u.backups = u.backups[1:]
	}
	return u.cleanup()
}

func (u *discardUndo) cleanup() error {
	if u.dir == "" {
		return nil
	}
	if err := os.RemoveAll(u.dir); err != nil {
		return err
	}
	u.dir = ""
	return nil
}

func (b discardBackup) restore(root *os.Root, current fs.FileInfo) (err error) {
	name := filepath.FromSlash(b.name)
	if b.missing {
		if current == nil {
			return nil
		}
		if !sameDiscardFile(current, b.created) {
			return fmt.Errorf("gitx: discard backup cannot remove changed file %q", b.name)
		}
		return root.Remove(name)
	}
	dir := path.Dir(b.name)
	if err := root.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
		return err
	}
	temp := filepath.FromSlash(path.Join(dir, ".huncrow-restore-"+rand.Text()))
	if b.mode&fs.ModeSymlink != 0 {
		if err := root.Symlink(b.link, temp); err != nil {
			return err
		}
	} else if err := b.writeRegular(root, temp); err != nil {
		return err
	}
	if err := root.Rename(temp, name); err != nil {
		return errors.Join(err, root.Remove(temp))
	}
	return nil
}

func sameDiscardFile(left, right fs.FileInfo) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return os.SameFile(left, right) && left.Size() == right.Size() &&
		left.ModTime().Equal(right.ModTime()) && left.Mode() == right.Mode()
}

func (b discardBackup) writeRegular(root *os.Root, temp string) (err error) {
	target, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, target.Close())
		if err != nil {
			err = errors.Join(err, root.Remove(temp))
		}
	}()
	source, err := os.Open(b.file)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	if _, err := io.Copy(target, source); err != nil {
		return err
	}
	return target.Chmod(b.mode)
}
