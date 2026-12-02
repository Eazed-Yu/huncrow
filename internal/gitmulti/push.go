package gitmulti

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"

	"github.com/Licoy/huncrow/internal/gitx"
)

// ErrInvalidPushGraph reports invalid parent indices or cyclic dependencies.
var ErrInvalidPushGraph = errors.New("gitmulti: invalid push dependencies")

// PushTarget is one repository to push. Parent indexes the containing
// repository in the batch, or is -1. Path is the slash path in that parent.
// A PushTarget can be shared by value between goroutines.
type PushTarget struct {
	Target
	Options gitx.RemoteOptions
	Parent  int
	Path    string
}

// PushPreviewResult is the local push preview of one repository. It can
// be shared by value if its slices and error are treated as read-only.
type PushPreviewResult struct {
	Result
	Preview gitx.PushPreview
	// Unpushed lists child paths whose recorded commits are neither on a
	// remote-tracking ref of the child nor in the child's outgoing preview.
	Unpushed []string
	// NeedsChild lists child paths whose recorded commits are only in the
	// child's outgoing preview. Those children must be pushed first.
	NeedsChild []string
}

// PushPreviewAll previews targets in input order with at most four concurrent
// reads. Limit caps each repository's preview. It can be called from any
// goroutine. Keep targets unchanged during the call.
func PushPreviewAll(ctx context.Context, targets []PushTarget, limit int) []PushPreviewResult {
	_, children, err := pushOrder(targets)
	previews := make([]PushPreviewResult, len(targets))
	repos := make([]Target, len(targets))
	for i, target := range targets {
		previews[i].Result = Result{Target: target.Target, Err: err}
		repos[i] = target.Target
	}
	if err != nil {
		return previews
	}
	const readLimit = 4
	results := run(ctx, repos, readLimit, func(ctx context.Context, i int, t Target) error {
		preview, err := t.Repo.PushPreview(ctx, targets[i].Options, limit)
		previews[i].Preview = preview
		return err
	})
	checks := run(ctx, repos, readLimit, func(ctx context.Context, i int, t Target) error {
		if len(children[i]) == 0 || results[i].Err != nil {
			return nil
		}
		source, err := pushPreviewSource(ctx, t.Repo, targets[i].Options.Source)
		if err != nil {
			return err
		}
		for _, child := range children[i] {
			if err := previews[i].readSubmodule(ctx, source, targets[child], previews[child].Preview.Commits); err != nil {
				return err
			}
		}
		return nil
	})
	for i, result := range results {
		if result.Err == nil && len(children[i]) != 0 {
			result.Err = checks[i].Err
		}
		previews[i].Result = result
	}
	return previews
}

func pushPreviewSource(ctx context.Context, repo *gitx.Repo, source string) (string, error) {
	const localPrefix = "refs/heads/"
	switch {
	case source == "":
		return "HEAD", nil
	case source == "HEAD" || strings.HasPrefix(source, localPrefix):
		return source, nil
	}
	// Push chooses an exact local branch before resolving the name as a revision.
	branches, err := repo.Branches(ctx)
	if err != nil {
		return "", err
	}
	for _, branch := range branches {
		if !branch.Remote && branch.Name == source {
			return localPrefix + source, nil
		}
	}
	return source, nil
}

func (r *PushPreviewResult) readSubmodule(ctx context.Context, source string, child PushTarget, commits []gitx.LogCommit) error {
	commit, err := r.Target.Repo.SubmoduleCommitAt(ctx, source, child.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if child.Repo == nil {
		return ErrNoRepo
	}
	pushed, err := child.Repo.Pushed(ctx, commit)
	if err != nil && !errors.Is(err, gitx.ErrUnknownRev) {
		return err
	}
	if pushed[commit] {
		return nil
	}
	if slices.ContainsFunc(commits, func(c gitx.LogCommit) bool { return c.Hash == commit }) {
		r.NeedsChild = append(r.NeedsChild, child.Path)
	} else {
		r.Unpushed = append(r.Unpushed, child.Path)
	}
	return nil
}

// PushResult is the outcome of pushing one repository. It can be shared
// by value if its Blocked slice and error are treated as read-only.
type PushResult struct {
	Result
	Blocked []string // Submodule paths that kept this parent from being pushed.
}

// PushAll pushes serially, with children before parents and input order among
// each level, and returns results in input order. A parent is pushed even if
// a child failed; Git's submodule check refuses it only when it records a
// commit missing from the child's remotes. It can be called from any
// goroutine. Keep targets unchanged during the call. Progress calls within
// the batch are serialized.
func PushAll(ctx context.Context, targets []PushTarget, progress Progress) []PushResult {
	order, children, err := pushOrder(targets)
	results := make([]PushResult, len(targets))
	for i, target := range targets {
		results[i].Result = Result{Target: target.Target, Err: err}
	}
	var mu sync.Mutex
	for _, i := range order {
		r := &results[i]
		ctxErr := ctx.Err()
		if ctxErr != nil {
			for _, child := range children[i] {
				if results[child].Err != nil || results[child].Skipped {
					r.Blocked = append(r.Blocked, targets[child].Path)
				}
			}
		}
		// A failed child does not skip its parent: the parent may record a
		// commit that is already on the child's remote. The parent's push runs
		// with --recurse-submodules=check, so Git refuses only when a recorded
		// commit is really missing.
		switch {
		case len(r.Blocked) != 0:
			r.Skipped = true
			r.Err = errors.Join(&gitx.SubmoduleNotPushedError{Paths: r.Blocked}, ctxErr)
		case ctxErr != nil:
			r.Skipped, r.Err = true, ctxErr
		case r.Target.Repo == nil:
			r.Err = ErrNoRepo
		default:
			options := targets[i].Options
			options.CheckSubmodules = options.CheckSubmodules || len(children[i]) != 0
			r.Err = r.Target.Repo.Push(ctx, options, boundProgress(&mu, progress, r.Target))
			var blocked *gitx.SubmoduleNotPushedError
			if errors.As(r.Err, &blocked) {
				r.Blocked = blocked.Paths
			}
		}
	}
	return results
}

func pushOrder(targets []PushTarget) (order []int, children [][]int, err error) {
	children = make([][]int, len(targets))
	remaining := make([]int, len(targets))
	for i, target := range targets {
		parent := target.Parent
		if parent == -1 {
			continue
		}
		if parent < -1 || parent >= len(targets) || parent == i {
			return nil, nil, fmt.Errorf("%w: target %d has parent %d", ErrInvalidPushGraph, i, parent)
		}
		children[parent] = append(children[parent], i)
		remaining[parent]++
	}
	order = make([]int, 0, len(targets))
	for i, count := range remaining {
		if count == 0 {
			order = append(order, i)
		}
	}
	for start := 0; start < len(order); {
		end := len(order)
		for _, i := range order[start:end] {
			parent := targets[i].Parent
			if parent == -1 {
				continue
			}
			remaining[parent]--
			if remaining[parent] == 0 {
				order = append(order, parent)
			}
		}
		slices.Sort(order[end:])
		start = end
	}
	if len(order) != len(targets) {
		return nil, nil, fmt.Errorf("%w: parent cycle", ErrInvalidPushGraph)
	}
	return order, children, nil
}
