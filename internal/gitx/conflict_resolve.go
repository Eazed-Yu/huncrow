package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Licoy/huncrow/internal/fsutil"
)

// ResolveOurs takes index stage 2 for each path and marks it resolved.
// If that stage is missing, it removes the file.
func (r *Repo) ResolveOurs(ctx context.Context, paths ...string) error {
	return r.resolveConflictSide(ctx, 2, paths)
}

// ResolveTheirs takes index stage 3 for each path and marks it resolved.
// If that stage is missing, it removes the file.
func (r *Repo) ResolveTheirs(ctx context.Context, paths ...string) error {
	return r.resolveConflictSide(ctx, 3, paths)
}

func (r *Repo) resolveConflictSide(ctx context.Context, stage int, paths []string) error {
	return r.withConflicts(ctx, paths, func(root *os.Root, targets []conflictPath) error {
		var keep, remove []string
		var index strings.Builder
		for _, target := range targets {
			if err := r.verifyLineWorktree(root, target.rel, target.worktree); err != nil {
				return err
			}
			entry := target.stages[stage]
			if entry.oid == "" {
				remove = append(remove, target.rel)
				continue
			}
			keep = append(keep, target.rel)
			fmt.Fprintf(&index, "%s %s 0\t%s\x00", entry.mode, entry.oid, target.rel)
		}
		if len(keep) != 0 {
			side := "--ours"
			if stage == 3 {
				side = "--theirs"
			}
			if err := r.runConflictPaths(ctx, append([]string{"checkout", side, "--"}, keep...)...); err != nil {
				return err
			}
		}
		if len(remove) != 0 {
			if err := r.runConflictPaths(ctx, append([]string{"rm", "-f", "--"}, remove...)...); err != nil {
				return err
			}
		}
		if len(keep) == 0 {
			return nil
		}
		// Stage the selected objects exactly, including executable and symlink
		// modes Git cannot infer on every filesystem.
		opts := commandOptions{stdin: strings.NewReader(index.String())}
		_, err := r.runWith(ctx, opts, "-c", noFileMonitor, "update-index", "-z", "--index-info")
		return err
	})
}

// Resolve atomically writes a regular file and stages it, preserving existing
// permissions. Unless force is true, conflict markers return ErrMarkers.
func (r *Repo) Resolve(ctx context.Context, rel string, content []byte, force bool) error {
	return r.withConflicts(ctx, []string{rel}, func(root *os.Root, targets []conflictPath) error {
		if !force && hasConflictMarkers(content) {
			return fmt.Errorf("%w: %q", ErrMarkers, rel)
		}
		return r.writeConflictResolution(ctx, root, targets[0], content)
	})
}

func (r *Repo) writeConflictResolution(ctx context.Context, root *os.Root, target conflictPath, content []byte) (err error) {
	perm, err := target.resolutionPermissions()
	if err != nil {
		return err
	}
	name := filepath.FromSlash(target.rel)
	dir := filepath.Dir(name)
	if target.worktree == nil {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	parent, err := root.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	check, err := checkLineParent(root, parent, dir, func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.trust != nil {
			if err := r.trust.Validate(); err != nil {
				return err
			}
		}
		return r.verifyLineWorktree(root, target.rel, target.worktree)
	})
	if err != nil {
		return err
	}
	info, err := fsutil.WriteRootAtomic(parent, filepath.Base(name), content, fsutil.AtomicWriteOptions{
		Perm: perm, NoReplace: target.worktree == nil, BeforeCommit: check,
	})
	if errors.Is(err, fsutil.ErrDestinationChanged) || target.worktree == nil && errors.Is(err, fs.ErrExist) {
		return errors.Join(ErrChanged, err)
	}
	if err != nil {
		return err
	}
	if err := r.verifyConflictResolution(root, target.rel, info, content); err != nil {
		return err
	}
	return r.runConflictPaths(ctx, "add", "-A", "--", target.rel)
}

func (r *Repo) verifyConflictResolution(root *os.Root, rel string, written fs.FileInfo, content []byte) error {
	actual, err := r.lineWorktreeInfo(root, rel)
	if err != nil {
		return err
	}
	if !samePublishedLineFile(actual, written) {
		return ErrChanged
	}
	data, err := readWorktreeFile(root, rel, actual)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, content) {
		return ErrChanged
	}
	return r.verifyLineWorktree(root, rel, actual)
}

func (p conflictPath) resolutionPermissions() (fs.FileMode, error) {
	if p.worktree != nil {
		if !p.worktree.Mode().IsRegular() {
			return 0, fmt.Errorf("gitx: %q is not a regular file: %w", p.rel, errNonLineFile)
		}
		return p.worktree.Mode().Perm(), nil
	}
	for _, stage := range [...]int{2, 3, 1} {
		switch p.stages[stage].mode {
		case "100755":
			return 0o755, nil
		case "100644":
			return 0o644, nil
		}
	}
	return 0, fmt.Errorf("gitx: %q has no regular file version: %w", p.rel, errNonLineFile)
}

// MarkResolved stages the selected working-tree paths as resolved. Unless force
// is true, it checks every path for markers before staging any path.
func (r *Repo) MarkResolved(ctx context.Context, force bool, paths ...string) error {
	return r.withConflicts(ctx, paths, func(root *os.Root, targets []conflictPath) error {
		var marked []string
		if !force {
			for _, target := range targets {
				content, err := readWorktreeFile(root, target.rel, target.worktree)
				if err != nil {
					return err
				}
				if hasConflictMarkers(content) {
					marked = append(marked, target.rel)
				}
			}
		}
		if len(marked) != 0 {
			return fmt.Errorf("%w: %q", ErrMarkers, marked)
		}
		args := []string{"add", "-A", "--"}
		for _, target := range targets {
			if err := r.verifyLineWorktree(root, target.rel, target.worktree); err != nil {
				return err
			}
			args = append(args, target.rel)
		}
		return r.runConflictPaths(ctx, args...)
	})
}

func (r *Repo) runConflictPaths(ctx context.Context, args ...string) error {
	opts := commandOptions{env: []string{"GIT_GLOB_PATHSPECS=0", "GIT_NOGLOB_PATHSPECS=0", "GIT_ICASE_PATHSPECS=0"}}
	_, err := r.runWith(ctx, opts, append([]string{"--literal-pathspecs", "-c", noFileMonitor}, args...)...)
	return err
}
