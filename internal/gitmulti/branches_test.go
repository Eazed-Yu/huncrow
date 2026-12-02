package gitmulti

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Licoy/huncrow/internal/gitx"
)

func TestReadBranchesAndCommon(t *testing.T) {
	git := newTestGit(t)
	targets := newBranchTargets(t, git, "one", "two")
	first, second := targets[0].Repo.Root(), targets[1].Repo.Root()
	for _, dir := range []string{first, second} {
		testGit(t, git, dir, "branch", "alpha")
		testGit(t, git, dir, "branch", "zulu")
		addBranchRemote(t, git, dir, "origin")
		testGit(t, git, dir, "push", "origin", "HEAD:refs/heads/shared")
	}
	testGit(t, git, first, "branch", "topic")
	addBranchRemote(t, git, second, "office/upstream")
	testGit(t, git, second, "push", "office/upstream", "HEAD:refs/heads/topic")
	testGit(t, git, second, "push", "office/upstream", "HEAD:refs/heads/shared")

	later := git
	later.Env = append(slices.Clone(git.Env), "GIT_COMMITTER_DATE=2090-01-01T00:00:00Z")
	testGit(t, later, first, "switch", "zulu")
	testGit(t, later, first, "commit", "--allow-empty", "-m", "newest branch")
	testGit(t, later, first, "switch", "main")

	read := ReadBranches(t.Context(), targets, 2)
	if len(read) != len(targets) {
		t.Fatalf("ReadBranches returned %d repositories", len(read))
	}
	for i, repo := range read {
		head := testGit(t, git, targets[i].Repo.Root(), "rev-parse", "HEAD")
		if repo.Target != targets[i] || repo.Err != nil || repo.Current != "main" || repo.Detached || repo.Head != head {
			t.Errorf("repo %d = %+v, want attached main (%s)", i, repo, head)
		}
	}
	common := Common(read)
	if common.Current != "main" || common.Diverged ||
		!slices.Equal(common.Local, []string{"zulu", "alpha", "main"}) ||
		!slices.Equal(common.Remote, []string{"origin/shared"}) ||
		!slices.Equal(common.Checkoutable, []string{"zulu", "alpha", "main", "topic"}) {
		t.Fatalf("Common = %+v", common)
	}
	single := Common(read[:1])
	if single.Diverged || single.Current != "main" ||
		!slices.Equal(single.Local, []string{"zulu", "alpha", "main", "topic"}) ||
		!slices.Equal(single.Remote, []string{"origin/shared"}) {
		t.Fatalf("Common with one repository = %+v", single)
	}

	bad := Target{Name: "missing repository"}
	withError := ReadBranches(t.Context(), append([]Target{bad}, targets...), 0)
	if withError[0].Target != bad || !errors.Is(withError[0].Err, ErrNoRepo) || withError[0].Current != "" {
		t.Fatalf("ReadBranches for missing repo = %+v", withError[0])
	}
	remaining := Common(withError)
	if !remaining.Diverged || remaining.Current != "main" ||
		!slices.Equal(remaining.Local, common.Local) || !slices.Equal(remaining.Checkoutable, common.Checkoutable) {
		t.Errorf("Common with missing repo = %+v", remaining)
	}
}

func TestReadBranchesDifferentHeads(t *testing.T) {
	git := newTestGit(t)
	targets := newBranchTargets(t, git, "one", "two")
	first, second := targets[0].Repo.Root(), targets[1].Repo.Root()
	testGit(t, git, second, "switch", "-c", "other")
	if common := Common(ReadBranches(t.Context(), targets, 1)); common.Current != "" || !common.Diverged {
		t.Errorf("Common on different branches = %+v", common)
	}
	for _, dir := range []string{first, second} {
		testGit(t, git, dir, "switch", "--detach")
	}
	read := ReadBranches(t.Context(), targets, 2)
	for i, repo := range read {
		head := testGit(t, git, targets[i].Repo.Root(), "rev-parse", "HEAD")
		if repo.Err != nil || !repo.Detached || repo.Current != "" || repo.Head != head {
			t.Errorf("detached repository = %+v, want HEAD %s", repo, head)
		}
	}
	if common := Common(read); common.Current != "" || !common.Diverged {
		t.Errorf("Common on different detached commits = %+v", common)
	}
	// Both targets now observe the same detached commit.
	targets[1].Repo = targets[0].Repo
	if common := Common(ReadBranches(t.Context(), targets, 2)); common.Current != "" || common.Diverged {
		t.Errorf("Common on the same detached commit = %+v", common)
	}

	unborn := ReadBranches(t.Context(), []Target{{Repo: newTestRepo(t, git)}}, 1)[0]
	if unborn.Err != nil || unborn.Detached || unborn.Current != "main" || unborn.Head != "" || len(unborn.Branches) != 0 {
		t.Errorf("unborn repository = %+v", unborn)
	}
}

func newBranchTargets(t *testing.T, git gitx.Git, names ...string) []Target {
	t.Helper()
	targets := make([]Target, 0, len(names))
	for _, name := range names {
		repo := newTestRepo(t, git)
		commitSharedFile(t, git, repo, name+" base\n")
		targets = append(targets, Target{Repo: repo, Name: name})
	}
	return targets
}

func addBranchRemote(t *testing.T, git gitx.Git, dir, name string) {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "remote.git")
	testGit(t, git, "", "init", "--bare", "--template=", "--", bare)
	testGit(t, git, dir, "remote", "add", name, bare)
}
