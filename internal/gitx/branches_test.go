package gitx

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func TestBranchesAndCheckout(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	if branches, err := repo.Branches(ctx); len(branches) != 0 || err != nil {
		t.Fatalf("Branches on unborn repository = %+v, %v", branches, err)
	}
	repo.git.Env = append(repo.git.Env, "GIT_COMMITTER_DATE=2024-04-01T00:00:00Z")
	first := commitEmptyBranchTest(t, repo, "first")
	if err := repo.CreateBranch(ctx, "base", first, false); err != nil {
		t.Fatal(err)
	}
	if branch := string(repoGit(t, repo, "symbolic-ref", "--short", "HEAD")); branch != "main\n" {
		t.Fatalf("CreateBranch without checkout switched to %q", branch)
	}
	if err := repo.CreateBranch(ctx, "side", "", true); err != nil {
		t.Fatal(err)
	}
	repo.git.Env = append(repo.git.Env, "GIT_COMMITTER_DATE=2024-04-02T00:00:00Z")
	remote := commitEmptyBranchTest(t, repo, "remote feature")
	repoGit(t, repo, "remote", "add", "origin", filepath.Join(t.TempDir(), "remote"))
	repoGit(t, repo, "update-ref", "refs/remotes/origin/feature", remote)
	repoGit(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/feature")
	if err := repo.Checkout(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	repo.git.Env = append(repo.git.Env, "GIT_COMMITTER_DATE=2024-04-03T00:00:00Z")
	local := commitEmptyBranchTest(t, repo, "local main")
	repoGit(t, repo, "branch", "--set-upstream-to=origin/feature", "main")

	branches, err := repo.Branches(ctx)
	if err != nil {
		t.Fatal(err)
	}
	main := Branch{Name: "main", Current: true, Upstream: "origin/feature", Ahead: 1, Behind: 1, Commit: local}
	base := Branch{Name: "base", Commit: first}
	remoteFeature := Branch{Name: "origin/feature", Remote: true, Commit: remote}
	if len(branches) != 4 || branches[0] != main || branches[3] != base ||
		(branches[1] != remoteFeature && branches[2] != remoteFeature) {
		t.Fatalf("Branches = %+v", branches)
	}

	if err := repo.CreateBranch(ctx, "origin/feature", local, false); err != nil {
		t.Fatal(err)
	}
	if err := repo.Checkout(ctx, "origin/feature"); err != nil {
		t.Fatal(err)
	}
	if branch := string(repoGit(t, repo, "symbolic-ref", "HEAD")); branch != "refs/heads/origin/feature\n" {
		t.Fatalf("Checkout chose %q over exact local branch", branch)
	}
	repoGit(t, repo, "switch", "--", "main")
	repoGit(t, repo, "branch", "-D", "origin/feature")
	if err := repo.Checkout(ctx, "origin/feature"); err != nil {
		t.Fatal(err)
	}
	if upstream := string(repoGit(t, repo, "for-each-ref", "--format=%(upstream)", "refs/heads/feature")); upstream != "refs/remotes/origin/feature\n" {
		t.Fatalf("remote Checkout upstream = %q", upstream)
	}
	if err := repo.Checkout(ctx, "missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Checkout missing = %v", err)
	}
}

func TestParseBranchRecordRejectsInvalidFields(t *testing.T) {
	hash := strings.Repeat("a", 40)
	for _, fields := range [][]string{
		{"refs/heads/main"},
		{"refs/other/main", "", "*", "", hash},
		{"refs/heads/main", "", "?", "", hash},
		{"refs/heads/main", "", "*", "ahead 1, ahead 2", hash},
		{"refs/heads/main", "", "*", "behind 0", hash},
		{"refs/heads/main", "", "*", "", "no-hash"},
	} {
		if _, err := parseBranchRecord(strings.Join(fields, "\x00")); err == nil {
			t.Fatalf("invalid branch record was accepted: %v", fields)
		}
	}
}

func commitEmptyBranchTest(t *testing.T, repo *Repo, message string) string {
	t.Helper()
	if err := repo.Commit(t.Context(), message, CommitOptions{AllowEmpty: true}); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "HEAD")))
}
