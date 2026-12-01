package gitx

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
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
	"unicode/utf8"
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
	Name   string              `json:"path"`
	File   string              `json:"file,omitempty"`
	Before discardFingerprint  `json:"before"`
	After  *discardFingerprint `json:"after,omitempty"`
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
			dir, err := os.MkdirTemp(absolute, discardBackupPrefix)
			if err != nil {
				return nil, err
			}
			u.dir = dir
		}
		backup, err := backingFile(root, target, u.dir, strconv.Itoa(i))
		if err != nil {
			return nil, err
		}
		backups[target.name] = backup
	}
	return backups, nil
}

func backingFile(root *os.Root, target discardTarget, dir, file string) (_ discardBackup, err error) {
	backup := discardBackup{Name: target.name}
	if !utf8.ValidString(target.name) {
		return backup, fmt.Errorf("gitx: discard backup requires a UTF-8 path: %q", target.name)
	}
	var copyTo io.Writer = io.Discard
	if target.info != nil && target.info.Mode().IsRegular() {
		output, err := os.OpenFile(filepath.Join(dir, file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return backup, err
		}
		defer func() { err = errors.Join(err, output.Close()) }()
		backup.File, copyTo = file, output
		defer func() {
			if err == nil {
				err = output.Sync()
			}
		}()
	}
	backup.Before, err = fingerprintDiscardFile(root, target.name, target.info, copyTo)
	return backup, err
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
// If restoring a tracked file fails, another call retries the remaining entries.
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
	if u.dir == "" {
		return nil
	}
	manifest, err := readDiscardManifest(u.dir)
	if errors.Is(err, fs.ErrNotExist) {
		// Another Undo or RestoreDiscardBackup completed this operation.
		if _, dirErr := os.Lstat(u.dir); errors.Is(dirErr, fs.ErrNotExist) {
			u.dir, u.backups = "", nil
			return nil
		}
	}
	if err != nil {
		return err
	}
	if !manifest.belongsTo(u.repo) {
		return errors.New("gitx: discard backup belongs to a different worktree")
	}
	u.backups = manifest.Backups
	if len(u.backups) == 0 {
		return u.cleanup()
	}
	defer func() { err = u.recoveryError(err) }()
	root, err := os.OpenRoot(u.repo.root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	for i := 0; i < len(u.backups); {
		backup := u.backups[i]
		if restoreErr := backup.restore(root, u); restoreErr != nil {
			err = errors.Join(err, restoreErr)
			i++
			continue
		}
		left := append([]discardBackup(nil), u.backups[:i]...)
		left = append(left, u.backups[i+1:]...)
		if saveErr := u.saveManifest(left); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		u.backups = left
	}
	if len(u.backups) == 0 {
		err = errors.Join(err, u.cleanup())
	}
	return err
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

func (b discardBackup) restore(root *os.Root, u *discardUndo) error {
	current, err := u.repo.discardFile(root, b.Name)
	if err != nil {
		return err
	}
	observed, err := fingerprintDiscardFile(root, b.Name, current, io.Discard)
	if err != nil {
		return err
	}
	if observed.sameContents(b.Before) {
		// Restoring already succeeded, possibly before the last checkpoint.
		return nil
	}
	if observed.Exists && (b.After == nil || !observed.sameContents(*b.After) || !observed.Time.Equal(b.After.Time)) {
		return fmt.Errorf("gitx: discard backup cannot overwrite or remove changed file %q", b.Name)
	}
	return b.restoreContents(root, u, current)
}

func (b discardBackup) restoreContents(root *os.Root, u *discardUndo, current fs.FileInfo) (err error) {
	name := filepath.FromSlash(b.Name)
	if !b.Before.Exists {
		if err := b.verifyRestoreFile(root, u.repo, current); err != nil {
			return err
		}
		return root.Remove(name)
	}
	dir := path.Dir(b.Name)
	if err := root.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
		return err
	}
	link := b.Before.Mode&fs.ModeSymlink != 0
	if link && current == nil {
		return root.Symlink(b.Before.Link, name)
	}
	temp := filepath.FromSlash(path.Join(dir, ".huncrow-restore-"+rand.Text()))
	if link {
		if err := root.Symlink(b.Before.Link, temp); err != nil {
			return err
		}
	} else if err := b.writeRegular(root, temp, u.dir); err != nil {
		return err
	}
	defer func() {
		if removeErr := root.Remove(temp); !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	if current == nil {
		return root.Link(temp, name)
	}
	if err := b.verifyRestoreFile(root, u.repo, current); err != nil {
		return err
	}
	return root.Rename(temp, name)
}

func (b discardBackup) verifyRestoreFile(root *os.Root, repo *Repo, expected fs.FileInfo) error {
	if err := repo.verifyDiscardFile(root, b.Name, expected); err != nil {
		return err
	}
	current, err := fingerprintDiscardFile(root, b.Name, expected, io.Discard)
	if err == nil && !current.sameContents(*b.After) {
		err = fmt.Errorf("gitx: discard backup cannot overwrite or remove changed file %q", b.Name)
	}
	return err
}

func (r *Repo) verifyDiscardFile(root *os.Root, name string, expected fs.FileInfo) error {
	current, err := r.discardFile(root, name)
	if err == nil && !sameDiscardFile(current, expected) {
		err = fmt.Errorf("gitx: discard path %q changed after preflight", name)
	}
	return err
}

func sameDiscardFile(left, right fs.FileInfo) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return os.SameFile(left, right) && left.Size() == right.Size() &&
		left.ModTime().Equal(right.ModTime()) && left.Mode() == right.Mode()
}

func (b discardBackup) writeRegular(root *os.Root, temp, backupDir string) (err error) {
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
	backupPath := filepath.Join(backupDir, b.File)
	if err := checkDiscardBackupPath(backupPath, false); err != nil {
		return err
	}
	source, err := os.Open(backupPath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(target, hash), source); err != nil {
		return err
	}
	if [32]byte(hash.Sum(nil)) != b.Before.Sum {
		return fmt.Errorf("gitx: discard backup for %q has changed", b.Name)
	}
	if err := target.Chmod(b.Before.Mode); err != nil {
		return err
	}
	return target.Sync()
}
