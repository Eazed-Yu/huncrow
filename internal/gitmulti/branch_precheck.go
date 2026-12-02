package gitmulti

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Licoy/huncrow/internal/gitx"
)

func (b branchBatch) precheck(ctx context.Context, targets []Target) ([]branchPlan, BatchResult) {
	plans := make([]branchPlan, len(targets))
	result := BatchResult{Repos: make([]RepoOutcome, len(targets))}
	var problems []Problem
	for i, target := range targets {
		outcome := &result.Repos[i]
		outcome.Target = target
		plan, problem := b.checkTarget(ctx, target)
		outcome.Final, plans[i] = plan.branch, plan
		if problem != nil {
			problem.Target = target
			problems = append(problems, *problem)
		}
	}
	if len(problems) != 0 {
		result.Precheck = &PrecheckError{Problems: problems}
		for i := range result.Repos {
			result.Repos[i].Skipped = true
		}
	}
	return plans, result
}

func (b branchBatch) checkTarget(ctx context.Context, target Target) (branchPlan, *Problem) {
	repo := target.Repo
	if repo == nil {
		return branchPlan{}, &Problem{Kind: ProblemError, Err: ErrNoRepo}
	}
	status, err := repo.Status(ctx)
	if err != nil {
		return branchPlan{}, &Problem{Kind: ProblemError, Err: err}
	}
	plan := branchPlan{branch: status.Branch, head: status.Head, detached: status.Detached}
	if problem := b.checkWorkingTree(ctx, repo, status); problem != nil {
		return plan, problem
	}
	remote, problem := b.checkBranchRef(ctx, repo, status.Head)
	plan.remote = remote
	return plan, problem
}

func (b branchBatch) checkWorkingTree(ctx context.Context, repo *gitx.Repo, status gitx.Status) *Problem {
	if status.Operation.Kind != gitx.OpNone || status.Merging || status.Rebasing {
		return &Problem{Kind: ProblemOperation}
	}
	// Status displays the operation's best-effort details. Check separately
	// so an unreadable marker is a precheck error rather than a clean state.
	operation, err := repo.Operation(ctx)
	if operation.Kind != gitx.OpNone {
		return &Problem{Kind: ProblemOperation}
	}
	if err != nil {
		return &Problem{Kind: ProblemError, Err: err}
	}
	if b.checkout {
		if paths := dirtyPaths(status.Files); len(paths) != 0 {
			return &Problem{Kind: ProblemDirty, Paths: paths}
		}
	}
	return nil
}

func dirtyPaths(files []gitx.FileStatus) []string {
	const maxPaths = 20
	var paths []string
	for _, file := range files {
		if file.Index == '?' || file.Index == '!' {
			continue
		}
		sub := file.SubmoduleState
		if file.Submodule && file.Index == '.' && sub.Untracked && !sub.CommitChanged && !sub.Modified {
			continue // Only untracked files in the submodule made it appear dirty.
		}
		paths = append(paths, file.Path)
		if len(paths) == maxPaths {
			break
		}
	}
	return paths
}

func (b branchBatch) checkBranchRef(ctx context.Context, repo *gitx.Repo, head string) (string, *Problem) {
	if b.kind == branchMerge {
		_, err := repo.ResolveRev(ctx, b.name)
		if errors.Is(err, gitx.ErrUnknownRev) {
			return "", &Problem{Kind: ProblemMissingBranch}
		}
		if err != nil {
			return "", &Problem{Kind: ProblemError, Err: err}
		}
		return "", nil
	}
	branches, err := repo.Branches(ctx)
	if err != nil {
		return "", &Problem{Kind: ProblemError, Err: err}
	}
	for _, branch := range branches {
		if !branch.Remote && branch.Name == b.name {
			if b.kind == branchCreate {
				return "", &Problem{Kind: ProblemBranchExists}
			}
			return "", nil
		}
	}
	if b.kind == branchCreate {
		if head == "" {
			return "", &Problem{Kind: ProblemError, Err: fmt.Errorf("gitmulti: create branch from HEAD: %w", gitx.ErrNoCommits)}
		}
		return "", nil
	}
	return uniqueTrackingBranch(ctx, repo, branches, b.name)
}

func uniqueTrackingBranch(ctx context.Context, repo *gitx.Repo, branches []gitx.Branch, name string) (string, *Problem) {
	missing := &Problem{Kind: ProblemMissingBranch}
	if name == "" {
		return "", missing
	}
	// Candidate refs have the requested suffix, including its preceding slash.
	// Skip remote config resolution when no ref can supply the branch.
	if !slices.ContainsFunc(branches, func(branch gitx.Branch) bool {
		return branch.Remote && strings.HasSuffix(branch.Name, "/"+name)
	}) {
		return "", missing
	}
	remotes, err := readRemoteNames(ctx, repo)
	if err != nil {
		return "", &Problem{Kind: ProblemError, Err: err}
	}
	tracking := indexBranches(branches, remotes).tracking[name].Name
	if tracking == "" {
		return "", missing
	}
	return tracking, nil
}
