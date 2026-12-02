package gitx

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// MergeOptions selects merge behavior and can be shared by value.
type MergeOptions struct {
	NoFF, FFOnly, Squash, NoCommit bool
	Message                        string
}

// Merge merges rev into the current branch. Conflicts return ErrConflicts
// and leave the repository ready for resolution.
func (r *Repo) Merge(ctx context.Context, rev string, o MergeOptions) error {
	if err := validateRefArgument(rev); err != nil {
		return err
	}
	if o.NoFF && o.FFOnly {
		return errors.New("gitx: --no-ff and --ff-only cannot be combined")
	}
	return r.write(ctx, func() error {
		args := o.args()
		if r.git.versionAtLeast(2, 27) {
			args = append(args, "--no-autostash")
		}
		return r.runIntegration(ctx, append(args, "--", rev)...)
	})
}

func (o MergeOptions) args() []string {
	args := []string{"-c", "merge.autoStash=false", "merge", "--no-edit", "--no-overwrite-ignore"}
	switch {
	case o.NoFF:
		args = append(args, "--no-ff")
	case o.FFOnly:
		args = append(args, "--ff-only")
	default:
		args = append(args, "--ff")
	}
	if o.Squash {
		args = append(args, "--squash")
	} else {
		args = append(args, "--no-squash")
	}
	if o.NoCommit || o.Squash {
		args = append(args, "--no-commit")
	} else {
		args = append(args, "--commit")
	}
	if o.Message != "" {
		args = append(args, "-m", o.Message)
	}
	return args
}

// Rebase rebases the current branch onto onto without user interaction.
// Conflicts return ErrConflicts and leave the rebase in progress.
func (r *Repo) Rebase(ctx context.Context, onto string) error {
	if err := validateRefArgument(onto); err != nil {
		return err
	}
	return r.write(ctx, func() error { return r.rebase(ctx, false, onto) })
}

// RebaseBranch checks out the existing local branch and rebases it onto onto.
// The target revision is evaluated before checking out branch.
func (r *Repo) RebaseBranch(ctx context.Context, branch, onto string) error {
	if err := validateBranchArgument(branch); err != nil {
		return err
	}
	if err := validateRefArgument(onto); err != nil {
		return err
	}
	return r.write(ctx, func() error {
		exists, err := r.branchExists(ctx, localBranchPrefix+branch)
		if err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("gitx: local branch %q: %w", branch, fs.ErrNotExist)
		}
		return r.rebase(ctx, false, onto, branch)
	})
}

// rebase requires the write lock. Revisions must already have been validated.
func (r *Repo) rebase(ctx context.Context, autoStash bool, revs ...string) error {
	args := []string{"-c", "rebase.updateRefs=false", "rebase", "--no-autosquash", "--no-rebase-merges"}
	args = append(args, autostashArg(autoStash), "--")
	err := r.runIntegration(ctx, append(args, revs...)...)
	return r.rebaseLocalChangesError(ctx, err)
}

func autostashArg(enabled bool) string {
	if enabled {
		return "--autostash"
	}
	return "--no-autostash"
}

// isAutostashConflict reports whether a progress line says the autostash was
// kept because applying it conflicted. Git 2.56 reworded the message.
func isAutostashConflict(line string) bool {
	return line == "Applying autostash resulted in conflicts." ||
		line == "Your local changes are stashed, however applying them"
}

func (r *Repo) runIntegration(ctx context.Context, args ...string) error {
	var autostashConflict bool
	options := commandOptions{
		env: []string{"GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true", "GIT_MERGE_AUTOEDIT=no", "GIT_MERGE_VERBOSITY=1"},
		progress: func(line string) {
			autostashConflict = autostashConflict || isAutostashConflict(line)
		},
	}
	out, err := r.runWith(ctx, options, args...)
	if autostashConflict {
		return errors.Join(ErrConflicts, ErrStashConflict, err)
	}
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.HasPrefix(line, "CONFLICT (") || strings.HasPrefix(line, "Automatic merge failed;") {
			return fmt.Errorf("%w: %s: %w", ErrConflicts, line, err)
		}
	}
	return localChangesError(err)
}

func (r *Repo) rebaseLocalChangesError(ctx context.Context, err error) error {
	if err == nil || ctx.Err() != nil {
		return err
	}
	stderr := stashStderr(err)
	if !strings.Contains(stderr, "error: cannot rebase: You have unstaged changes.") &&
		!strings.Contains(stderr, "error: cannot rebase: Your index contains uncommitted changes.") {
		return err
	}
	status, statusErr := r.Status(ctx)
	if statusErr != nil {
		return errors.Join(err, statusErr)
	}
	var files []string
	for _, file := range status.Files {
		if file.Index != '?' && file.Index != '!' {
			files = append(files, file.Path)
		}
	}
	return &LocalChangesError{Files: files}
}
