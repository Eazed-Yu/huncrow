package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// SetTrasher sets how untracked files are moved to the platform trash.
func (r *Repo) SetTrasher(trasher Trasher) {
	r.settingsMu.Lock()
	defer r.settingsMu.Unlock()
	r.trasher = trasher
}

// SetBackupDir sets the directory in which Discard stores tracked-file backups.
func (r *Repo) SetBackupDir(dir string) {
	r.settingsMu.Lock()
	defer r.settingsMu.Unlock()
	r.backupDir = dir
}

// Discard restores tracked working-tree files from HEAD and trashes untracked
// files. Its result can undo tracked changes already attempted even on error.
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
		if len(state.backups) == 0 && len(state.trashed) == 0 {
			return errors.Join(err, state.cleanup())
		}
		undo = Undo{state: state}
		return err
	})
	return undo, err
}

func (r *Repo) applyDiscard(ctx context.Context, root *os.Root, targets []discardTarget, backups map[string]discardBackup, trasher Trasher, undo *discardUndo) error {
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		current, err := r.discardFile(root, target.name)
		if err != nil {
			return err
		}
		if !sameDiscardFile(target.info, current) {
			return fmt.Errorf("gitx: discard path %q changed after preflight", target.name)
		}
		if target.tracked {
			backup := backups[target.name]
			_, err := r.run(ctx, "--literal-pathspecs", "restore", "--worktree", "--source=HEAD", "--", target.name)
			if err == nil && backup.missing {
				backup.created, err = r.discardFile(root, target.name)
			}
			undo.backups = append(undo.backups, backup)
			if err != nil {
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
