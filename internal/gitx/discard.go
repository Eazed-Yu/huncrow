package gitx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Licoy/huncrow/internal/recovery"
)

// SetTrasher sets the platform trash outside Windows recovery.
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
			if len(state.trashed) == 0 && len(state.quarantined) == 0 {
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
		if err := undo.trashUntracked(root, target, trasher); err != nil {
			return err
		}
	}
	return nil
}

func (u *discardUndo) trashUntracked(root *os.Root, target discardTarget, trasher Trasher) error {
	name := filepath.FromSlash(target.name)
	if recovery.Enabled {
		item, err := recovery.Quarantine(root, name, target.info)
		if item.ID != "" {
			u.quarantined = append(u.quarantined, item)
		}
		if err != nil {
			return fmt.Errorf("gitx: trash %q: %w", target.name, err)
		}
		return nil
	}
	if err := trasher.Trash(filepath.Join(root.Name(), name)); err != nil {
		return fmt.Errorf("gitx: trash %q: %w", target.name, err)
	}
	u.trashed = append(u.trashed, target.name)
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

// Empty reports whether there are any tracked or Windows recovery backups left.
func (u Undo) Empty() bool {
	if u.state == nil {
		return true
	}
	u.state.mu.Lock()
	defer u.state.mu.Unlock()
	return len(u.state.backups) == 0 && len(u.state.quarantined) == 0
}

// Restore writes back tracked backups and Windows recovery items. It reports
// files moved to the platform trash and retries remaining entries on another call.
func (u Undo) Restore() error {
	if u.state == nil {
		return nil
	}
	state := u.state
	return state.repo.write(context.Background(), state.restore)
}

func (u *discardUndo) restore() error {
	u.mu.Lock()
	defer u.mu.Unlock()

	err := u.restoreTracked()
	for i := 0; i < len(u.quarantined); {
		restoreErr := recovery.Restore(u.repo.root, u.quarantined[i].ID)
		if restoreErr != nil {
			err = errors.Join(err, restoreErr)
			i++
			continue
		}
		u.quarantined = append(u.quarantined[:i], u.quarantined[i+1:]...)
	}
	if len(u.trashed) > 0 {
		err = errors.Join(err, fmt.Errorf("gitx: recover these files from the platform trash: %s", strings.Join(u.trashed, ", ")))
	}
	return u.recoveryError(err)
}
