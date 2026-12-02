package gitx

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRecentBranches(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	if got, err := repo.RecentBranches(ctx, 5); len(got) != 0 || err != nil {
		t.Fatalf("RecentBranches on unborn HEAD = %q, %v", got, err)
	}
	commitEmptyBranchTest(t, repo, "root")
	for _, name := range []string{"side/a", "side/b", "temporary", "unvisited"} {
		if err := repo.CreateBranch(ctx, name, "", false); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"side/a", "side/b", "side/a", "temporary", "main"} {
		if err := repo.Checkout(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.DeleteBranch(ctx, "temporary", false); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.RecentBranches(ctx, 5); !slices.Equal(got, []string{"side/a", "side/b"}) || err != nil {
		t.Fatalf("RecentBranches = %q, %v", got, err)
	}
	if got, err := repo.RecentBranches(ctx, 1); !slices.Equal(got, []string{"side/a"}) || err != nil {
		t.Fatalf("limited RecentBranches = %q, %v", got, err)
	}
	if got, err := repo.RecentBranches(ctx, 0); len(got) != 0 || err != nil {
		t.Fatalf("zero-limit RecentBranches = %q, %v", got, err)
	}
	if err := repo.CheckoutRevision(ctx, "unvisited"); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.RecentBranches(ctx, 5); !slices.Equal(got, []string{"main", "side/a", "side/b"}) || err != nil {
		t.Fatalf("RecentBranches with detached HEAD = %q, %v", got, err)
	}
}

func TestBranchesWithPrunedUpstream(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	repo.git.Env = append(repo.git.Env, "GIT_COMMITTER_DATE=2024-04-07T11:10:05+08:00")
	hash := commitEmptyBranchTest(t, repo, "remote commit")
	addBranchTestRemote(t, repo)
	repoGit(t, repo, "push", "origin", "main:refs/heads/feature")

	if err := repo.SetUpstream(ctx, "main", "origin/feature"); err != nil {
		t.Fatal(err)
	}
	branches, err := repo.Branches(ctx)
	when := time.Date(2024, 4, 7, 3, 10, 5, 0, time.UTC)
	if err != nil || len(branches) != 2 {
		t.Fatalf("Branches = %+v, %v", branches, err)
	}
	for _, branch := range branches {
		if branch.Gone || branch.Commit != hash || branch.Subject != "remote commit" || !branch.When.Equal(when) {
			t.Fatalf("Branch metadata = %+v", branch)
		}
	}
	repoGit(t, repo, "push", "origin", "--delete", "feature")
	repoGit(t, repo, "fetch", "--prune")
	branches, err = repo.Branches(ctx)
	if err != nil || len(branches) != 1 || !branches[0].Gone || branches[0].Upstream != "origin/feature" {
		t.Fatalf("Branches after remote deletion = %+v, %v", branches, err)
	}
}

func TestBranchManagement(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	commitEmptyBranchTest(t, repo, "base")
	addBranchTestRemote(t, repo)
	repoGit(t, repo, "push", "origin", "main")
	if err := repo.CreateBranch(ctx, "old", "", false); err != nil {
		t.Fatal(err)
	}
	if err := repo.RenameBranch(ctx, "old", "renamed"); err != nil {
		t.Fatal(err)
	}
	if got := string(repoGit(t, repo, "branch", "--list", "--format=%(refname:short)", "old", "renamed")); got != "renamed\n" {
		t.Fatalf("renamed branch = %q", got)
	}
	if err := repo.SetUpstream(ctx, "renamed", "origin/main"); err != nil {
		t.Fatal(err)
	}
	if got := string(repoGit(t, repo, "for-each-ref", "--format=%(upstream)", "refs/heads/renamed")); got != "refs/remotes/origin/main\n" {
		t.Fatalf("configured upstream = %q", got)
	}
	if err := repo.SetUpstream(ctx, "renamed", ""); err != nil {
		t.Fatal(err)
	}
	if got := string(repoGit(t, repo, "for-each-ref", "--format=%(upstream)", "refs/heads/renamed")); got != "\n" {
		t.Fatalf("unset upstream = %q", got)
	}
	if err := repo.DeleteBranch(ctx, "renamed", false); err != nil {
		t.Fatalf("DeleteBranch on merged branch = %v", err)
	}
	if err := repo.DeleteBranch(ctx, "main", true); err == nil || !strings.Contains(err.Error(), "current branch") {
		t.Fatalf("DeleteBranch on current branch = %v", err)
	}

	if err := repo.CreateBranch(ctx, "unique", "", true); err != nil {
		t.Fatal(err)
	}
	commitEmptyBranchTest(t, repo, "unique commit")
	if err := repo.Checkout(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteBranch(ctx, "unique", false); !errors.Is(err, ErrNotMerged) {
		t.Fatalf("DeleteBranch on unmerged branch = %v", err)
	}
	if err := repo.DeleteBranch(ctx, "unique", true); err != nil {
		t.Fatalf("forced DeleteBranch = %v", err)
	}
}

func addBranchTestRemote(t *testing.T, repo *Repo) {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "remote.git")
	if _, err := repo.git.run(t.Context(), "", commandOptions{}, "init", "--bare", "--", bare); err != nil {
		t.Fatal(err)
	}
	repoGit(t, repo, "remote", "add", "origin", bare)
}
