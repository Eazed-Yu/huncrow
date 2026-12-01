package gitx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// SetTrasher sets how untracked files are moved to the platform trash.
func (r *Repo) SetTrasher(trasher Trasher) {
	r.settingsMu.Lock()
	defer r.settingsMu.Unlock()
	r.trasher = trasher
}

// SetBackupDir sets the private persistent directory for tracked-file backups.
func (r *Repo) SetBackupDir(dir string) {
	r.settingsMu.Lock()
	defer r.settingsMu.Unlock()
	r.backupDir = dir
}

// Discard restores tracked working-tree files from HEAD and trashes untracked
// files. The tracked changes already attempted can be recovered even on error.
func (r *Repo) Discard(ctx context.Context, paths ...string) (Undo, error) {
	if len(paths) == 0 {
		return Undo{}, nil
	}
	var undo Undo
	err := r.write(ctx, func() (err error) {
		r.settingsMu.RLock()
		trasher, backupDir := r.trasher, r.backupDir
		r.settingsMu.RUnlock()
		root, err := os.OpenRoot(r.root)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, root.Close()) }()
		targets, err := r.discardTargets(ctx, root, paths, trasher)
		if err != nil {
			return err
		}
		state := &discardUndo{repo: r}
		backups, err := state.backupTargets(ctx, root, targets, backupDir)
		if err == nil {
			err = r.applyDiscard(ctx, root, targets, backups, trasher, state)
		}
		if len(state.backups) == 0 {
			err = errors.Join(err, state.cleanup())
			if len(state.trashed) == 0 {
				return err
			}
		}
		undo = Undo{state: state}
		return state.recoveryError(err)
	})
	return undo, err
}

func (r *Repo) applyDiscard(ctx context.Context, root *os.Root, targets []discardTarget, backups map[string]discardBackup, trasher Trasher, undo *discardUndo) error {
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := r.verifyDiscardFile(root, target.name, target.info); err != nil {
			return err
		}
		if target.tracked {
			if err := r.discardTracked(ctx, root, target, backups[target.name], undo); err != nil {
				return err
			}
			continue
		}
		if err := trasher.Trash(filepath.Join(r.root, filepath.FromSlash(target.name))); err != nil {
			return fmt.Errorf("gitx: trash %q: %w", target.name, err)
		}
		undo.trashed = append(undo.trashed, target.name)
	}
	return nil
}

func (r *Repo) discardTracked(ctx context.Context, root *os.Root, target discardTarget, backup discardBackup, undo *discardUndo) error {
	next := append(undo.backups, backup)
	if err := undo.saveManifest(next); err != nil {
		return err
	}
	undo.backups = next
	if err := r.verifyDiscardFile(root, target.name, target.info); err != nil {
		return err
	}
	if _, err := r.run(ctx, "--literal-pathspecs", "restore", "--worktree", "--source=HEAD", "--", target.name); err != nil {
		return err
	}
	info, err := r.discardFile(root, target.name)
	if err != nil {
		return err
	}
	after, err := fingerprintDiscardFile(root, target.name, info, io.Discard)
	if err != nil {
		return err
	}
	last := &undo.backups[len(undo.backups)-1]
	last.After = &after
	if err := undo.saveManifest(undo.backups); err != nil {
		last.After = nil
		return err
	}
	return nil
}
