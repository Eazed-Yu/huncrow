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
	"path/filepath"
	"unicode/utf8"

	"github.com/Licoy/huncrow/internal/fsutil"
)

// RevertLines reverses selected index-to-working-tree changes from a
// FileVersions snapshot and returns an Undo for the original file.
func (r *Repo) RevertLines(ctx context.Context, rel string, from FileVersions, sel []LineSelection) (Undo, error) {
	var undo Undo
	err := r.write(ctx, func() (err error) {
		root, err := r.openLineRoot(rel)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, root.Close()) }()
		current, err := r.checkedLineVersions(ctx, root, rel, from, false)
		if err != nil {
			return err
		}
		if err := r.checkLineAttrs(ctx, rel); err != nil {
			return err
		}
		before := current.working()
		working, err := r.cleanLineWorktree(ctx, root, rel, current)
		if err != nil {
			return err
		}
		after, err := selectFileLines(current.index(), working, sel, true)
		if err != nil || after.sameContent(working) {
			return err
		}
		if current.Mode != "120000" {
			after, err = r.checkoutLineFile(ctx, rel, after)
			if err != nil || after.sameContent(before) {
				return err
			}
		}
		if after.mode == "120000" && after.exists && !utf8.Valid(after.data) {
			return fmt.Errorf("gitx: invalid link target for %q", rel)
		}
		change := lineRevert{rel: rel, original: current.worktree, before: before, after: after}
		undo, err = r.applyLineRevert(ctx, root, change)
		return err
	})
	return undo, err
}

type lineRevert struct {
	rel           string
	original      fs.FileInfo
	before, after lineFile
}

func (r *Repo) applyLineRevert(ctx context.Context, root *os.Root, change lineRevert) (Undo, error) {
	dir, err := r.discardBackupDir()
	if err != nil {
		return Undo{}, err
	}
	state := &discardUndo{repo: r}
	target := discardTarget{name: change.rel, info: change.original, tracked: true}
	backups, err := state.backupTargets(ctx, root, []discardTarget{target}, dir)
	if err != nil {
		return Undo{}, errors.Join(err, state.cleanup())
	}
	backup := backups[change.rel]
	if !change.before.matchesFingerprint(backup.Before) {
		return Undo{}, errors.Join(ErrChanged, state.cleanup())
	}
	pending := []discardBackup{backup}
	if err := state.saveManifest(pending); err != nil {
		return Undo{}, errors.Join(err, state.cleanup())
	}

	attempted := false
	check := func() error {
		if err := r.checkLineRevert(ctx, root, change, backup.Before); err != nil {
			return err
		}
		attempted = true
		return nil
	}
	written, err := change.publish(root, check)
	if !attempted {
		return Undo{}, errors.Join(err, state.cleanup())
	}
	state.backups = pending
	return state.checkpointLineRevert(root, change, written, err)
}

func (r *Repo) checkLineRevert(ctx context.Context, root *os.Root, change lineRevert, before discardFingerprint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.trust != nil {
		if err := r.trust.Validate(); err != nil {
			return err
		}
	}
	if err := r.verifyLineWorktree(root, change.rel, change.original); err != nil {
		return err
	}
	fingerprint, err := fingerprintDiscardFile(root, change.rel, change.original, io.Discard)
	if err == nil && !fingerprint.sameContents(before) {
		err = ErrChanged
	}
	return err
}

func (c lineRevert) publish(root *os.Root, check func() error) (_ fs.FileInfo, err error) {
	name := filepath.FromSlash(c.rel)
	if !c.after.exists {
		if err := check(); err != nil {
			return nil, err
		}
		return nil, root.Remove(name)
	}
	dir, leaf := filepath.Dir(name), filepath.Base(name)
	if c.original == nil {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	parent, err := root.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	beforeCommit, err := checkLineParent(root, parent, dir, check)
	if err != nil {
		return nil, err
	}
	if c.after.mode == "120000" {
		return publishLineLink(parent, leaf, string(c.after.data), c.original == nil, beforeCommit)
	}
	perm := fs.FileMode(0o644)
	if c.after.mode == "100755" {
		perm = 0o755
	}
	info, err := fsutil.WriteRootAtomic(parent, leaf, c.after.data, fsutil.AtomicWriteOptions{
		Perm: perm, NoReplace: c.original == nil, BeforeCommit: beforeCommit,
	})
	if errors.Is(err, fsutil.ErrDestinationChanged) {
		err = errors.Join(ErrChanged, err)
	}
	return info, err
}

func checkLineParent(root, parent *os.Root, dir string, check func() error) (func() error, error) {
	opened, err := parent.Stat(".")
	if err != nil {
		return nil, err
	}
	return func() error {
		current, err := root.Lstat(dir)
		if err != nil {
			return err
		}
		if !current.IsDir() || !os.SameFile(current, opened) {
			return ErrChanged
		}
		return check()
	}, nil
}

func publishLineLink(parent *os.Root, leaf, target string, missing bool, check func() error) (_ fs.FileInfo, err error) {
	if missing {
		if err := check(); err != nil {
			return nil, err
		}
		if err := parent.Symlink(target, leaf); err != nil {
			return nil, err
		}
		return parent.Lstat(leaf)
	}
	temp := ".huncrow-link-" + rand.Text()
	if err := parent.Symlink(target, temp); err != nil {
		return nil, err
	}
	defer func() {
		if removeErr := parent.Remove(temp); !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	info, err := parent.Lstat(temp)
	if err != nil {
		return nil, err
	}
	if err := check(); err != nil {
		return nil, err
	}
	return info, parent.Rename(temp, leaf)
}

func (u *discardUndo) checkpointLineRevert(root *os.Root, change lineRevert, written fs.FileInfo, writeErr error) (Undo, error) {
	undo := Undo{state: u}
	actual, err := u.repo.lineWorktreeInfo(root, change.rel)
	if err != nil {
		return undo, u.recoveryError(errors.Join(writeErr, err))
	}
	observed, err := fingerprintDiscardFile(root, change.rel, actual, io.Discard)
	if err != nil {
		return undo, u.recoveryError(errors.Join(writeErr, err))
	}
	backup := &u.backups[0]
	if writeErr != nil && observed.sameContents(backup.Before) && sameDiscardFile(actual, change.original) {
		return Undo{}, errors.Join(writeErr, u.cleanup())
	}
	if !samePublishedLineFile(actual, written) || !change.after.matchesFingerprint(observed) {
		err = errors.Join(writeErr, ErrChanged)
		return undo, u.recoveryError(err)
	}
	backup.After = &observed
	if err := u.saveManifest(u.backups); err != nil {
		backup.After = nil
		return undo, u.recoveryError(errors.Join(writeErr, err))
	}
	return undo, u.recoveryError(writeErr)
}

func samePublishedLineFile(actual, staged fs.FileInfo) bool {
	if actual == nil || staged == nil {
		return actual == nil && staged == nil
	}
	// A Windows FileInfo may resolve identity lazily via the old temp path.
	return actual.Size() == staged.Size() && actual.Mode() == staged.Mode() && actual.ModTime().Equal(staged.ModTime())
}

func (f lineFile) matchesFingerprint(fingerprint discardFingerprint) bool {
	if f.exists != fingerprint.Exists {
		return false
	}
	if !f.exists {
		return true
	}
	if f.mode == "120000" {
		return fingerprint.Mode&fs.ModeSymlink != 0 && string(f.data) == fingerprint.Link
	}
	return fingerprint.Mode.IsRegular() && sha256.Sum256(f.data) == fingerprint.Sum
}
