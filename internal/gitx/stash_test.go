package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStashPushOptions(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	stashes := wantStashes(t, repo, 0)
	if stashes != nil {
		t.Fatalf("empty stash list = %+v", stashes)
	}
	if err := repo.StashPush(ctx, StashOptions{}); !errors.Is(err, ErrNothingToStash) {
		t.Fatalf("clean unborn stash push = %v", err)
	}
	putGitFile(t, repo, "tracked", "base")
	if err := repo.StashPush(ctx, StashOptions{IncludeUntracked: true}); err == nil || errors.Is(err, ErrNothingToStash) {
		t.Fatalf("dirty unborn stash push = %v", err)
	}
	putGitFile(t, repo, "other", "base")
	repoGit(t, repo, "add", "--all")
	repoGit(t, repo, "commit", "-m", "base")
	repo.git.Env = append(repo.git.Env, "GIT_COMMITTER_DATE=2024-04-03T14:00:00+08:00")
	putGitFile(t, repo, "tracked", "staged")
	putGitFile(t, repo, "other", "other staged")
	putGitFile(t, repo, "addition", "new staged file")
	repoGit(t, repo, "add", "--", "tracked", "other", "addition")
	putGitFile(t, repo, "tracked", "unstaged")
	putGitFile(t, repo, "other", "unstashed")
	untracked := "-untracked"
	if runtime.GOOS != "windows" {
		untracked = ":(glob)*"
	}
	putGitFile(t, repo, untracked, "untracked")
	putGitFile(t, repo, "untouched", "not selected")
	message := "-说明:  first line\n\n   second paragraph\n"
	if err := repo.StashPush(ctx, StashOptions{
		Message: message, KeepIndex: true, IncludeUntracked: true, Paths: []string{"tracked", "addition", untracked},
	}); err != nil {
		t.Fatal(err)
	}
	got := wantStashes(t, repo, 1)[0]
	when := time.Date(2024, time.April, 3, 6, 0, 0, 0, time.UTC)
	if got.Index != 0 || got.Branch != "main" || got.Message != message || !got.When.Equal(when) ||
		got.Hash != strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "refs/stash"))) {
		t.Fatalf("stash = %+v, want main, exact message %q and time %s", got, message, when)
	}
	wantWorktree(t, repo, "tracked", "staged")
	wantWorktree(t, repo, "other", "unstashed")
	wantWorktree(t, repo, "addition", "new staged file")
	wantWorktree(t, repo, "untouched", "not selected")
	if got := string(repoGit(t, repo, "show", ":other")); got != "other staged" {
		t.Fatalf("unselected staged content = %q", got)
	}
	if !slices.Equal(strings.Fields(string(repoGit(t, repo, "diff", "--cached", "--name-only"))), []string{"addition", "other", "tracked"}) {
		t.Fatal("keep-index did not preserve the staged change")
	}
	if _, err := os.Stat(filepath.Join(repo.Root(), untracked)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("selected untracked file remains: %v", err)
	}
	wantFiles := []CommitFile{
		{Path: "addition", Status: 'A'},
		{Path: "other", Status: 'M'},
		{Path: "tracked", Status: 'M'},
		{Path: untracked, Status: 'A'},
	}
	if files, err := repo.StashFiles(ctx, 0); err != nil || !slices.Equal(files, wantFiles) {
		t.Fatalf("stash files = %+v, %v, want %+v", files, err, wantFiles)
	}
	repoGit(t, repo, "reset", "--hard", "HEAD")
	if err := repo.StashPush(ctx, StashOptions{}); !errors.Is(err, ErrNothingToStash) {
		t.Fatalf("stash push with only unselected untracked files = %v", err)
	}
	wantStashes(t, repo, 1)
}

func TestStashApplyRestoreIndex(t *testing.T) {
	repo := stashTestRepo(t, "tracked")
	ctx := t.Context()
	putGitFile(t, repo, "tracked", "staged")
	repoGit(t, repo, "add", "--", "tracked")
	putGitFile(t, repo, "tracked", "unstaged")
	pushStash(t, repo)
	repoGit(t, repo, "config", "stash.index", "true")
	if err := repo.StashApply(ctx, 0, false, false); err != nil {
		t.Fatal(err)
	}
	wantWorktree(t, repo, "tracked", "unstaged")
	if got := string(repoGit(t, repo, "diff", "--cached", "--name-only")); got != "" {
		t.Fatalf("apply without index staged %q", got)
	}
	wantStashes(t, repo, 1)
	repoGit(t, repo, "reset", "--hard", "HEAD")
	if err := repo.StashApply(ctx, 0, true, true); err != nil {
		t.Fatal(err)
	}
	wantStashes(t, repo, 0)
	wantWorktree(t, repo, "tracked", "unstaged")
	if got := string(repoGit(t, repo, "show", ":tracked")); got != "staged" {
		t.Fatalf("restored staged content = %q", got)
	}
}

func TestStashPushKeepIndexWithoutPaths(t *testing.T) {
	repo := stashTestRepo(t, "tracked")
	ctx := t.Context()
	putGitFile(t, repo, "tracked", "staged")
	repoGit(t, repo, "add", "--", "tracked")
	putGitFile(t, repo, "tracked", "unstaged")
	putGitFile(t, repo, "untracked", "included")
	if err := repo.StashPush(ctx, StashOptions{IncludeUntracked: true, KeepIndex: true}); err != nil {
		t.Fatal(err)
	}
	wantStashes(t, repo, 1)
	wantWorktree(t, repo, "tracked", "staged")
	if got := string(repoGit(t, repo, "show", ":tracked")); got != "staged" {
		t.Fatalf("kept index = %q, want staged content", got)
	}
	if _, err := os.Stat(filepath.Join(repo.Root(), "untracked")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("selected untracked file remains: %v", err)
	}
}

func TestStashApplyConflictsRetainEntry(t *testing.T) {
	repo := stashTestRepo(t, "tracked")
	ctx := t.Context()
	putGitFile(t, repo, "tracked", "stashed staged")
	repoGit(t, repo, "add", "--", "tracked")
	putGitFile(t, repo, "tracked", "stashed worktree")
	pushStash(t, repo)
	stash := wantStashes(t, repo, 1)[0]
	if stash.Branch != "main" || !strings.HasPrefix(stash.Message, "WIP on main: ") {
		t.Fatalf("default stash = %+v", stash)
	}
	putGitFile(t, repo, "tracked", "local worktree")
	wantLocalStashError(t, repo.StashApply(ctx, 0, true, false), "tracked")
	wantWorktree(t, repo, "tracked", "local worktree")
	repoGit(t, repo, "add", "--", "tracked")
	if err := repo.StashApply(ctx, 0, true, true); !errors.Is(err, ErrStashConflict) {
		t.Fatalf("index conflict = %v, want ErrStashConflict", err)
	}
	repoGit(t, repo, "commit", "-m", "conflicts with stash")
	repoGit(t, repo, "config", "merge.verbosity", "0")
	if err := repo.StashApply(ctx, 0, true, false); !errors.Is(err, ErrStashConflict) {
		t.Fatalf("merge conflict = %v, want ErrStashConflict", err)
	}
	if got := wantStashes(t, repo, 1)[0].Hash; got != stash.Hash {
		t.Fatalf("stash after conflicts = %s, want %s", got, stash.Hash)
	}
	if got := repoGit(t, repo, "ls-files", "--unmerged"); len(got) == 0 {
		t.Fatal("merge conflict did not leave unmerged index entries")
	}
}

func TestStashApplyUntrackedCollision(t *testing.T) {
	repo := stashTestRepo(t)
	ctx := t.Context()
	file := "-file with space"
	if runtime.GOOS != "windows" {
		file += "\nand\ttab"
	}
	putGitFile(t, repo, file, "stashed content")
	if err := repo.StashPush(ctx, StashOptions{IncludeUntracked: true, KeepIndex: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo.Root(), file)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("untracked working file remains after saving it: %v", err)
	}
	putGitFile(t, repo, file, "replacement content")
	wantLocalStashError(t, repo.StashApply(ctx, 0, true, false), file)
	wantWorktree(t, repo, file, "replacement content")
	wantStashes(t, repo, 1)
	if err := os.Remove(filepath.Join(repo.Root(), file)); err != nil {
		t.Fatal(err)
	}
	if err := repo.StashApply(ctx, 0, true, false); err != nil {
		t.Fatal(err)
	}
	wantWorktree(t, repo, file, "stashed content")
	wantStashes(t, repo, 0)
}

func TestStashBranchDropAndClear(t *testing.T) {
	repo := stashTestRepo(t, "tracked")
	ctx := t.Context()
	base := strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "HEAD")))
	putGitFile(t, repo, "tracked", "first")
	pushStash(t, repo)
	putGitFile(t, repo, "tracked", "second")
	repoGit(t, repo, "add", "--", "tracked")
	pushStash(t, repo)
	stashes := wantStashes(t, repo, 2)
	if stashes[1].Index != 1 || stashes[0].Hash == stashes[1].Hash {
		t.Fatalf("stash order = %+v", stashes)
	}
	if err := repo.write(ctx, func() error { return repo.stashDrop(ctx, 0, stashes[1].Hash) }); err == nil {
		t.Fatal("stashDrop accepted a changed selector")
	}
	if err := repo.StashDrop(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if got := wantStashes(t, repo, 1)[0].Hash; got != stashes[0].Hash {
		t.Fatalf("remaining stash = %s, want %s", got, stashes[0].Hash)
	}
	if err := repo.StashDrop(ctx, 1); err == nil {
		t.Fatal("stashDrop accepted an out-of-range index")
	}
	repoGit(t, repo, "commit", "--allow-empty", "-m", "advance head")
	if err := repo.StashBranch(ctx, 0, "--force"); err == nil {
		t.Fatal("stashBranch accepted an option as a branch name")
	}
	if err := repo.StashBranch(ctx, 0, "recovered"); err != nil {
		t.Fatal(err)
	}
	if got := string(repoGit(t, repo, "symbolic-ref", "HEAD")); got != "refs/heads/recovered\n" {
		t.Fatalf("stash branch HEAD = %q", got)
	}
	if got := strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "HEAD"))); got != base {
		t.Fatalf("stash branch base = %s, want %s", got, base)
	}
	if got := string(repoGit(t, repo, "show", ":tracked")); got != "second" {
		t.Fatalf("stash branch index = %q", got)
	}
	wantStashes(t, repo, 0)
	pushStash(t, repo)
	putGitFile(t, repo, "tracked", "third")
	pushStash(t, repo)
	if err := repo.StashClear(ctx); err != nil {
		t.Fatal(err)
	}
	wantStashes(t, repo, 0)
	repoGit(t, repo, "branch", "--", "refs/stash", stashes[0].Hash)
	if err := repo.StashApply(ctx, 0, false, false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stash apply used an unrelated branch: %v", err)
	}
}

func TestStashListStoreLabel(t *testing.T) {
	repo := stashTestRepo(t, "tracked")
	putGitFile(t, repo, "tracked", "modified")
	pushStash(t, repo)
	hash := wantStashes(t, repo, 1)[0].Hash
	putGitFile(t, repo, "tracked", "second stash")
	pushStash(t, repo)
	repoGit(t, repo, "stash", "store", "-m", "custom reflog label", hash)
	stash := wantStashes(t, repo, 3)[0]
	if stash.Hash != hash || stash.Message != "custom reflog label" || stash.Branch != "" {
		t.Fatalf("stored stash = %+v", stash)
	}
}

func stashTestRepo(t *testing.T, files ...string) *Repo {
	t.Helper()
	repo := newTestRepo(t)
	repoGit(t, repo, "config", "core.autocrlf", "false")
	for _, file := range files {
		putGitFile(t, repo, file, "base "+file+"\n")
	}
	repoGit(t, repo, "add", "--all")
	repoGit(t, repo, "commit", "--allow-empty", "-m", "base")
	return repo
}

func pushStash(t *testing.T, repo *Repo) {
	t.Helper()
	if err := repo.StashPush(t.Context(), StashOptions{}); err != nil {
		t.Fatal(err)
	}
}

func wantStashes(t *testing.T, repo *Repo, count int) []Stash {
	t.Helper()
	stashes, err := repo.Stashes(t.Context())
	if err != nil || len(stashes) != count {
		t.Fatalf("Stashes = %+v, %v, want %d entries", stashes, err, count)
	}
	return stashes
}

func wantLocalStashError(t *testing.T, err error, file string) {
	t.Helper()
	var local *LocalChangesError
	if !errors.Is(err, ErrLocalChanges) || !errors.As(err, &local) || !slices.Equal(local.Files, []string{file}) {
		t.Fatalf("stash apply = %v, want LocalChangesError for %q", err, file)
	}
}
