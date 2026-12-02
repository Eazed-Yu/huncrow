package gitx

import (
	"context"
	"fmt"
)

// ResetMode controls which local state Reset updates. It can be shared by value.
type ResetMode int

const (
	ResetSoft ResetMode = iota
	ResetMixed
	ResetHard
	ResetKeep
)

// Reset moves HEAD to rev. ResetHard returns recoverable copies of the tracked
// working-tree changes it discards. ResetKeep reports paths it cannot preserve.
func (r *Repo) Reset(ctx context.Context, rev string, mode ResetMode) (Undo, error) {
	modes := [...]string{"--soft", "--mixed", "--hard", "--keep"}
	if mode < 0 || int(mode) >= len(modes) {
		return Undo{}, fmt.Errorf("gitx: invalid reset mode %d", mode)
	}
	var undo Undo
	err := r.write(ctx, func() error {
		hash, err := r.ResolveRev(ctx, rev)
		if err != nil {
			return err
		}
		if mode == ResetHard {
			undo, err = r.resetHard(ctx, hash)
			return err
		}
		_, err = r.run(ctx, "reset", modes[mode], hash, "--")
		return localChangesError(err)
	})
	return undo, err
}

// CherryPick applies commits in the supplied order, oldest first. On a
// conflict, ErrConflicts is returned with the cherry-pick in progress.
func (r *Repo) CherryPick(ctx context.Context, commits ...string) error {
	return r.replayCommits(ctx, []string{"cherry-pick", "--"}, commits)
}

// Revert reverts commits in the supplied order, newest first, each as its own
// commit. On a conflict, ErrConflicts is returned with the revert in progress.
func (r *Repo) Revert(ctx context.Context, commits ...string) error {
	return r.replayCommits(ctx, []string{"revert", "--no-edit", "--"}, commits)
}

func (r *Repo) replayCommits(ctx context.Context, args, commits []string) error {
	if len(commits) == 0 {
		return nil
	}
	return r.write(ctx, func() error {
		for _, commit := range commits {
			hash, err := r.ResolveRev(ctx, commit)
			if err != nil {
				return err
			}
			args = append(args, hash)
		}
		return r.runIntegration(ctx, args...)
	})
}

// Pushed reports whether each supplied revision is reachable from any local
// remote-tracking ref. Map keys are the original revision arguments.
func (r *Repo) Pushed(ctx context.Context, commits ...string) (map[string]bool, error) {
	result := make(map[string]bool, len(commits))
	for _, commit := range commits {
		hash, err := r.ResolveRev(ctx, commit)
		if err != nil {
			return nil, err
		}
		out, err := r.run(ctx, "for-each-ref", "--count=1", "--format=%(refname)", "--contains="+hash, "--", "refs/remotes/")
		if err != nil {
			return nil, err
		}
		result[commit] = len(out) != 0
	}
	return result, nil
}
