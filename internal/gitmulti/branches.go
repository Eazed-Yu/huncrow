package gitmulti

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/Licoy/huncrow/internal/gitx"
)

// RepoBranches is one target's branch state. Share by value and treat its
// branch and remote slices and error as read-only.
type RepoBranches struct {
	Target   Target
	Current  string // Local branch name, empty when detached or on error.
	Head     string // Full commit of HEAD, empty for an unborn branch.
	Detached bool
	Branches []gitx.Branch
	Err      error

	remotes []string // Configured remote names disambiguate refs with slashes.
}

// ReadBranches reads every target's branches and HEAD in target order, with
// at most limit in flight. It can be called from any goroutine. Keep targets
// unchanged during the call and the result read-only when sharing it.
func ReadBranches(ctx context.Context, targets []Target, limit int) []RepoBranches {
	repos := make([]RepoBranches, len(targets))
	results := run(ctx, targets, limit, func(ctx context.Context, i int, t Target) error {
		status, err := t.Repo.Status(ctx)
		if err != nil {
			return err
		}
		branches, remotes, err := readBranchRefs(ctx, t.Repo)
		if err != nil {
			return err
		}
		repos[i] = RepoBranches{Head: status.Head, Detached: status.Detached, Branches: branches, remotes: remotes}
		if !status.Detached {
			repos[i].Current = status.Branch
		}
		return nil
	})
	for i, result := range results {
		repos[i].Target, repos[i].Err = result.Target, result.Err
	}
	return repos
}

func readBranchRefs(ctx context.Context, repo *gitx.Repo) ([]gitx.Branch, []string, error) {
	branches, err := repo.Branches(ctx)
	if err != nil || !slices.ContainsFunc(branches, func(b gitx.Branch) bool { return b.Remote }) {
		return branches, nil, err
	}
	remotes, err := readRemoteNames(ctx, repo)
	return branches, remotes, err
}

func readRemoteNames(ctx context.Context, repo *gitx.Repo) ([]string, error) {
	remotes, err := repo.Remotes(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(remotes))
	for i, remote := range remotes {
		names[i] = remote.Name
	}
	return names, nil
}

// CommonBranches describes what the repositories share. It can be shared
// by value with its name lists kept read-only.
type CommonBranches struct {
	Local  []string // Local names present in every repository.
	Remote []string // Remote-tracking names present in every repository.
	// Checkoutable includes names for which each repo has a local branch or
	// exactly one matching remote-tracking branch.
	Checkoutable []string
	Current      string // The current branch when all agree, else empty.
	Diverged     bool   // Current branches or detached HEADs differ.
}

// Common computes branch intersections without Git. It can be called from
// any goroutine with read-only snapshots.
func Common(repos []RepoBranches) CommonBranches {
	var common CommonBranches
	var first *RepoBranches
	var names branchNames
	for i := range repos {
		repo := &repos[i]
		if repo.Err != nil {
			common.Diverged = true
			continue
		}
		index := indexBranches(repo.Branches, repo.remotes)
		if first == nil {
			first, names = repo, index.names()
			common.Current = repo.Current
			continue
		}
		detached := repo.Detached
		if detached != first.Detached || detached && repo.Head != first.Head || !detached && repo.Current != first.Current {
			common.Diverged, common.Current = true, ""
		}
		names.retain(index)
	}
	common.Local = orderedBranchNames(names.local)
	common.Remote = orderedBranchNames(names.remote)
	common.Checkoutable = orderedBranchNames(names.checkoutable)
	return common
}

type branchIndex struct {
	local, remote, tracking map[string]gitx.Branch
}

func indexBranches(branches []gitx.Branch, remotes []string) branchIndex {
	index := branchIndex{map[string]gitx.Branch{}, map[string]gitx.Branch{}, map[string]gitx.Branch{}}
	for _, branch := range branches {
		if !branch.Remote {
			index.local[branch.Name] = branch
			continue
		}
		index.remote[branch.Name] = branch
		name := trackingBranchName(branch.Name, remotes)
		if name == "" {
			continue
		}
		if _, duplicate := index.tracking[name]; duplicate {
			index.tracking[name] = gitx.Branch{} // More than one remote can supply this name.
		} else {
			index.tracking[name] = branch
		}
	}
	return index
}

func trackingBranchName(ref string, remotes []string) string {
	var remote string
	for _, candidate := range remotes {
		if len(candidate) > len(remote) && strings.HasPrefix(ref, candidate+"/") {
			remote = candidate
		}
	}
	if remote != "" {
		return ref[len(remote)+1:]
	}
	_, name, _ := strings.Cut(ref, "/")
	return name
}

type branchNames struct {
	local, remote, checkoutable map[string]time.Time
}

func (index branchIndex) names() branchNames {
	names := branchNames{map[string]time.Time{}, map[string]time.Time{}, map[string]time.Time{}}
	for name, branch := range index.local {
		names.local[name], names.checkoutable[name] = branch.When, branch.When
	}
	for name, branch := range index.remote {
		names.remote[name] = branch.When
	}
	for name, branch := range index.tracking {
		when, local := names.checkoutable[name]
		if branch.Name != "" && (!local || branch.When.After(when)) {
			names.checkoutable[name] = branch.When
		}
	}
	return names
}

func (n branchNames) retain(index branchIndex) {
	for name := range n.local {
		if _, found := index.local[name]; !found {
			delete(n.local, name)
		}
	}
	for name := range n.remote {
		if _, found := index.remote[name]; !found {
			delete(n.remote, name)
		}
	}
	for name := range n.checkoutable {
		if _, local := index.local[name]; !local && index.tracking[name].Name == "" {
			delete(n.checkoutable, name)
		}
	}
}

func orderedBranchNames(dates map[string]time.Time) []string {
	var names []string
	for name := range dates {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int {
		if order := dates[b].Compare(dates[a]); order != 0 {
			return order
		}
		return cmp.Compare(a, b)
	})
	return names
}
