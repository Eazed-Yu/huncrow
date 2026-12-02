package gitx

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// RebaseAction describes a sequencer action. It can be shared by value.
type RebaseAction int

const (
	RebasePick RebaseAction = iota
	RebaseReword
	RebaseEdit
	RebaseSquash
	RebaseFixup
	RebaseDrop
)

// RebaseStep is one interactive rebase instruction. It can be shared by value.
type RebaseStep struct {
	Action  RebaseAction
	Hash    string
	Message string // New message for Reword, or an override on the last Squash in a chain.
}

var (
	// ErrMergesInRange reports a merge commit in a linear rebase plan.
	ErrMergesInRange = errors.New("gitx: the range contains merge commits")
	// ErrRebaseStopped reports a successful pause at an Edit step.
	ErrRebaseStopped = errors.New("gitx: the rebase stopped for editing")
)

// RebasePlan lists the commits in base..HEAD, oldest first, with Pick actions.
// The returned slice is caller-owned. Merge commits return ErrMergesInRange.
func (r *Repo) RebasePlan(ctx context.Context, base string) ([]RebaseStep, error) {
	hash, err := r.ResolveRev(ctx, base)
	if err != nil {
		return nil, err
	}
	head, err := r.head(ctx)
	if err != nil {
		return nil, err
	}
	return r.rebasePlan(ctx, hash, head)
}

// An empty base includes the root commit for the convenience rewrite methods.
func (r *Repo) rebasePlan(ctx context.Context, base, head string) ([]RebaseStep, error) {
	revs := head
	if base != "" {
		revs = base + ".." + head
	}
	out, err := r.run(ctx, "rev-list", "--parents", "--reverse", "--topo-order", revs, "--")
	if err != nil {
		return nil, err
	}
	var steps []RebaseStep
	for line := range strings.SplitSeq(strings.TrimSuffix(string(out), "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 2 {
			return nil, ErrMergesInRange
		}
		if len(fields) != 0 {
			steps = append(steps, RebaseStep{Action: RebasePick, Hash: fields[0]})
		}
	}
	return steps, nil
}

// InteractiveRebase runs the supplied steps in order without opening an
// editor. Include each commit from RebasePlan, using Drop to omit a commit.
// It returns ErrConflicts or ErrRebaseStopped when Git needs user input.
func (r *Repo) InteractiveRebase(ctx context.Context, base string, steps []RebaseStep) error {
	return r.write(ctx, func() error {
		hash, err := r.ResolveRev(ctx, base)
		if err != nil {
			return err
		}
		head, err := r.head(ctx)
		if err != nil {
			return err
		}
		plan, err := r.rebasePlan(ctx, hash, head)
		if err != nil {
			return err
		}
		steps, err := r.resolveRebaseSteps(ctx, plan, steps)
		if err != nil {
			return err
		}
		return r.interactiveRebase(ctx, hash, steps, false)
	})
}

func (r *Repo) resolveRebaseSteps(ctx context.Context, plan, steps []RebaseStep) ([]RebaseStep, error) {
	pending := make(map[string]bool, len(plan))
	for _, step := range plan {
		pending[step.Hash] = true
	}
	resolved := make([]RebaseStep, 0, len(steps))
	for _, step := range steps {
		hash := step.Hash
		if !pending[hash] {
			var err error
			hash, err = r.ResolveRev(ctx, hash)
			if err != nil {
				return nil, err
			}
		}
		if !pending[hash] {
			return nil, fmt.Errorf("gitx: rebase step %q is repeated or outside the range", step.Hash)
		}
		delete(pending, hash)
		step.Hash = hash
		resolved = append(resolved, step)
	}
	if len(pending) != 0 {
		return nil, errors.New("gitx: the rebase plan must specify an action for every commit in the range")
	}
	return resolved, nil
}
