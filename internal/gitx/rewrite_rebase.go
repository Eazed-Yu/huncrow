package gitx

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Reword changes the message of commit while preserving its tree. Rewording
// a non-HEAD commit requires a clean index and autostashes unstaged changes.
func (r *Repo) Reword(ctx context.Context, commit, message string) error {
	if err := validateRebaseMessage(message); err != nil {
		return err
	}
	return r.write(ctx, func() error {
		hash, err := r.ResolveRev(ctx, commit)
		if err != nil {
			return err
		}
		head, err := r.head(ctx)
		if err != nil {
			return err
		}
		if hash == head {
			options := commandOptions{stdin: strings.NewReader(message), env: []string{"GIT_EDITOR=true"}}
			args := append([]string{"commit"}, strings.Fields(amendMessageArgs)...)
			_, err = r.runWith(ctx, options, append(args, "-F", "-")...)
			return err
		}
		plan, err := r.rebasePlanFrom(ctx, hash, head)
		if err != nil {
			return err
		}
		staged, err := r.run(ctx, "diff", "--cached", "--name-only", "-z", "--no-renames", "--no-ext-diff",
			"--ignore-submodules=none", "--ita-invisible-in-index", "--")
		if err != nil {
			return err
		}
		if len(staged) != 0 {
			return &LocalChangesError{Files: strings.Split(strings.TrimSuffix(string(staged), "\x00"), "\x00")}
		}
		plan.steps[0].Action, plan.steps[0].Message = RebaseReword, message
		return r.interactiveRebase(ctx, plan.base, plan.steps, true)
	})
}

// Fixup squashes commits into target, an ancestor, keeping target's message.
// Commits are folded in their original history order.
func (r *Repo) Fixup(ctx context.Context, target string, commits ...string) error {
	if len(commits) == 0 {
		return nil
	}
	return r.write(ctx, func() error {
		hash, err := r.ResolveRev(ctx, target)
		if err != nil {
			return err
		}
		head, err := r.head(ctx)
		if err != nil {
			return err
		}
		plan, err := r.rebasePlanFrom(ctx, hash, head)
		if err != nil {
			return err
		}
		targets, err := r.rewriteTargets(ctx, commits)
		if err != nil {
			return err
		}
		steps, err := fixupRebaseSteps(plan.steps, targets)
		if err != nil {
			return err
		}
		return r.interactiveRebase(ctx, plan.base, steps, false)
	})
}

func fixupRebaseSteps(steps []RebaseStep, targets map[string]bool) ([]RebaseStep, error) {
	result := make([]RebaseStep, 1, len(steps))
	result[0] = steps[0]
	var rest []RebaseStep
	for _, step := range steps[1:] {
		if targets[step.Hash] {
			step.Action = RebaseFixup
			result = append(result, step)
		} else {
			rest = append(rest, step)
		}
	}
	if len(result)-1 != len(targets) {
		return nil, errors.New("gitx: every fixup commit must be a descendant of its target on the current branch")
	}
	return append(result, rest...), nil
}

// Drop removes commits from the current branch by rebasing its remaining
// commits. Dropping every commit including the root is unsupported.
func (r *Repo) Drop(ctx context.Context, commits ...string) error {
	if len(commits) == 0 {
		return nil
	}
	return r.write(ctx, func() error {
		head, err := r.head(ctx)
		if err != nil {
			return err
		}
		targets, err := r.rewriteTargets(ctx, commits)
		if err != nil {
			return err
		}
		plan, err := r.dropRebasePlan(ctx, head, targets)
		if err != nil {
			return err
		}
		return r.interactiveRebase(ctx, plan.base, plan.steps, false)
	})
}

func (r *Repo) dropRebasePlan(ctx context.Context, head string, targets map[string]bool) (rebaseRange, error) {
	out, err := r.run(ctx, "rev-list", "--first-parent", "--reverse", head, "--")
	if err != nil {
		return rebaseRange{}, err
	}
	ancestors := strings.Fields(string(out))
	first := slices.IndexFunc(ancestors, func(hash string) bool { return targets[hash] })
	if first < 0 {
		return rebaseRange{}, errors.New("gitx: no drop commits are on the current branch")
	}
	plan, err := r.rebasePlanFrom(ctx, ancestors[first], head)
	if err != nil {
		return rebaseRange{}, err
	}
	dropped := 0
	for i := range plan.steps {
		if targets[plan.steps[i].Hash] {
			plan.steps[i].Action = RebaseDrop
			dropped++
		}
	}
	if dropped != len(targets) {
		return rebaseRange{}, errors.New("gitx: every drop commit must be on the current branch")
	}
	if plan.base == "" && dropped == len(plan.steps) {
		return rebaseRange{}, errors.New("gitx: cannot drop every commit including the root")
	}
	return plan, nil
}

type rebaseRange struct {
	base  string
	steps []RebaseStep
}

func (r *Repo) rebasePlanFrom(ctx context.Context, first, head string) (rebaseRange, error) {
	_, err := r.run(ctx, "merge-base", "--is-ancestor", first, head)
	if hasExitCode(err, 1) {
		return rebaseRange{}, fmt.Errorf("gitx: commit %s is not on the current branch", first)
	}
	if err != nil {
		return rebaseRange{}, err
	}
	var plan rebaseRange
	hasParent, err := r.hasCommitParent(ctx, first)
	if hasParent && err == nil {
		plan.base, err = r.ResolveRev(ctx, first+"^")
	}
	if err != nil {
		return rebaseRange{}, err
	}
	plan.steps, err = r.rebasePlan(ctx, plan.base, head)
	return plan, err
}

func (r *Repo) rewriteTargets(ctx context.Context, commits []string) (map[string]bool, error) {
	targets := make(map[string]bool, len(commits))
	for _, commit := range commits {
		hash, err := r.ResolveRev(ctx, commit)
		if err != nil {
			return nil, err
		}
		if targets[hash] {
			return nil, fmt.Errorf("gitx: commit %q is repeated", commit)
		}
		targets[hash] = true
	}
	return targets, nil
}
