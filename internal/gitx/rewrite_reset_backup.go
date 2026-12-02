package gitx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
)

func (r *Repo) resetHard(ctx context.Context, hash string) (_ Undo, err error) {
	out, err := r.runWith(ctx, commandOptions{env: []string{"GIT_OPTIONAL_LOCKS=0"}},
		"status", "--porcelain=v2", "-z", "--untracked-files=no", "--no-renames", "--ignore-submodules=dirty")
	if err != nil {
		return Undo{}, err
	}
	status, err := parseStatus(out)
	if err != nil {
		return Undo{}, err
	}
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return Undo{}, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()

	state := &discardUndo{repo: r}
	if err := state.backupResetChanges(ctx, root, status.Files); err != nil {
		return Undo{}, errors.Join(err, state.cleanup())
	}
	_, resetErr := r.run(ctx, "reset", "--hard", "--no-recurse-submodules", hash, "--")
	if len(state.backups) == 0 {
		return Undo{}, resetErr
	}
	err = errors.Join(resetErr, state.finishResetBackup(root, resetErr == nil))
	if len(state.backups) == 0 {
		return Undo{}, err
	}
	return Undo{state: state}, state.recoveryError(err)
}

func (u *discardUndo) backupResetChanges(ctx context.Context, root *os.Root, files []FileStatus) error {
	targets, err := u.repo.resetBackupTargets(ctx, root, files)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return nil
	}
	dir, err := u.repo.discardBackupDir()
	if err != nil {
		return err
	}
	byName, err := u.backupTargets(ctx, root, targets, dir)
	if err != nil {
		return err
	}
	backups := make([]discardBackup, 0, len(targets))
	for _, target := range targets {
		if err := u.repo.verifyDiscardFile(root, target.name, target.info); err != nil {
			return err
		}
		backups = append(backups, byName[target.name])
	}
	if err := u.saveManifest(backups); err != nil {
		return err
	}
	u.backups = backups
	return nil
}

func (r *Repo) resetBackupTargets(ctx context.Context, root *os.Root, files []FileStatus) ([]discardTarget, error) {
	// Status can hide edits to entries marked assume-unchanged or skip-worktree.
	out, err := r.run(ctx, "ls-files", "-v", "--stage", "-z")
	if err != nil {
		return nil, err
	}
	paths := make(map[string]bool)
	for _, file := range files {
		if !file.Submodule {
			paths[file.Path] = true
		}
	}
	if err := addHiddenResetPaths(paths, string(out)); err != nil {
		return nil, err
	}
	var targets []discardTarget
	for _, file := range slices.Sorted(maps.Keys(paths)) {
		name, err := discardPath(file)
		if err != nil {
			return nil, err
		}
		info, err := r.discardFile(root, name)
		if err != nil {
			return nil, err
		}
		if info != nil || paths[file] {
			targets = append(targets, discardTarget{name: name, info: info, tracked: true})
		}
	}
	return targets, nil
}

func addHiddenResetPaths(paths map[string]bool, output string) error {
	for entry := range strings.SplitSeq(strings.TrimSuffix(output, "\x00"), "\x00") {
		if entry == "" {
			continue
		}
		meta, name, ok := strings.Cut(entry, "\t")
		if !ok || len(meta) < 9 || name == "" {
			return fmt.Errorf("gitx: invalid reset index record %q", entry)
		}
		if meta[2:8] == "160000" {
			continue
		}
		switch flag := meta[0]; {
		case flag == 'S' || flag == 's':
			// A sparse-checkout file may be absent, without a local deletion.
			if _, known := paths[name]; !known {
				paths[name] = false
			}
		case 'a' <= flag && flag <= 'z':
			paths[name] = true
		}
	}
	return nil
}

func (u *discardUndo) finishResetBackup(root *os.Root, succeeded bool) error {
	var result error
	pending := make([]discardBackup, 0, len(u.backups))
	for _, backup := range u.backups {
		after, err := u.resetFingerprint(root, backup.Name)
		result = errors.Join(result, err)
		if err == nil {
			if after.sameContents(backup.Before) {
				continue
			}
			if succeeded {
				backup.After = &after
			}
		}
		pending = append(pending, backup)
	}
	if err := u.saveManifest(pending); err != nil {
		return errors.Join(result, err)
	}
	u.backups = pending
	if len(pending) == 0 {
		result = errors.Join(result, u.cleanup())
	}
	return result
}

func (u *discardUndo) resetFingerprint(root *os.Root, name string) (discardFingerprint, error) {
	info, err := u.repo.discardFile(root, name)
	if err != nil {
		return discardFingerprint{}, err
	}
	return fingerprintDiscardFile(root, name, info, io.Discard)
}
