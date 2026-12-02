package gitx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestResetModes(t *testing.T) {
	for _, test := range []struct {
		name  string
		mode  ResetMode
		index string
		work  string
	}{
		{"soft", ResetSoft, "staged", "worktree"},
		{"mixed", ResetMixed, "head file", "worktree"},
		{"hard", ResetHard, "head file", "head file"},
		{"keep", ResetKeep, "staged", "worktree"},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := discardTestRepo(t, "file")
			base := readLastCommit(t, repo).Hash
			next := rewriteCommitFile(t, repo, "file", "changed", "next")
			putGitFile(t, repo, "file", "staged")
			repoGit(t, repo, "add", "--", "file")
			putGitFile(t, repo, "file", "worktree")
			undo, err := repo.Reset(t.Context(), base, test.mode)
			wantHead := base
			if test.mode == ResetKeep {
				var local *LocalChangesError
				if !errors.As(err, &local) || !reflect.DeepEqual(local.Files, []string{"file"}) {
					t.Fatalf("ResetKeep error = %v", err)
				}
				wantHead = next
			} else if err != nil {
				t.Fatal(err)
			}
			if got := readLastCommit(t, repo).Hash; got != wantHead {
				t.Errorf("HEAD = %s, want %s", got, wantHead)
			}
			if got := string(repoGit(t, repo, "show", ":file")); got != test.index {
				t.Errorf("index = %q, want %q", got, test.index)
			}
			wantWorktree(t, repo, "file", test.work)
			if undo.Empty() != (test.mode != ResetHard) {
				t.Fatalf("unexpected Undo for %s", test.name)
			}
			if test.mode == ResetHard {
				if err := undo.Restore(); err != nil {
					t.Fatal(err)
				}
				wantWorktree(t, repo, "file", "worktree")
			}
		})
	}
}

func TestResetHardTrackedBackup(t *testing.T) {
	repo := discardTestRepo(t, "delete", "rename", "assume", "staged")
	repoGit(t, repo, "rm", "--", "delete")
	repoGit(t, repo, "mv", "--", "rename", "renamed")
	putGitFile(t, repo, "staged", "index version")
	putGitFile(t, repo, "added", "index addition")
	repoGit(t, repo, "add", "--", "staged", "added")
	repoGit(t, repo, "update-index", "--assume-unchanged", "--", "assume")
	putGitFile(t, repo, "assume", "hidden local work")
	putGitFile(t, repo, "untracked", "untracked work")

	undo, err := repo.Reset(t.Context(), "HEAD", ResetHard)
	if err != nil || undo.Empty() {
		t.Fatalf("reset hard = %v, Undo empty = %v", err, undo.Empty())
	}
	wantWorktree(t, repo, "delete", "head delete")
	wantWorktree(t, repo, "rename", "head rename")
	wantWorktree(t, repo, "staged", "head staged")
	wantWorktree(t, repo, "assume", "head assume")
	wantWorktree(t, repo, "untracked", "untracked work")
	assertRewriteFileMissing(t, repo, "added")
	assertRewriteFileMissing(t, repo, "renamed")
	if err := undo.Restore(); err != nil {
		t.Fatal(err)
	}
	assertRewriteFileMissing(t, repo, "delete")
	assertRewriteFileMissing(t, repo, "rename")
	wantWorktree(t, repo, "renamed", "head rename")
	wantWorktree(t, repo, "staged", "index version")
	wantWorktree(t, repo, "added", "index addition")
	wantWorktree(t, repo, "assume", "hidden local work")
}

func TestResetHardPreflightAndFailure(t *testing.T) {
	repo := discardTestRepo(t, "file")
	putGitFile(t, repo, "file", "keep my work")
	for _, rev := range []string{"--help", "bad-revision"} {
		if _, err := repo.Reset(t.Context(), rev, ResetHard); !errors.Is(err, ErrUnknownRev) {
			t.Fatalf("ResetHard %q = %v", rev, err)
		}
	}
	lock := filepath.Join(repo.GitDir(), "index.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	undo, err := repo.Reset(t.Context(), "HEAD", ResetHard)
	if !errors.Is(err, ErrLocked) || !undo.Empty() {
		t.Fatalf("locked ResetHard = %v, Undo empty = %v", err, undo.Empty())
	}
	wantWorktree(t, repo, "file", "keep my work")
	entries, err := os.ReadDir(repo.backupDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("backups after prevented reset = %v, %v", entries, err)
	}
}

func TestCherryPickAndRevertOrder(t *testing.T) {
	repo := discardTestRepo(t, "file")
	base := readLastCommit(t, repo).Hash
	first := rewriteCommitFile(t, repo, "file", "first version", "first")
	second := rewriteCommitFile(t, repo, "file", "second version", "second")
	repoGit(t, repo, "switch", "-c", "replay", base)
	ctx := t.Context()
	if err := repo.CherryPick(ctx, first[:10], second); err != nil {
		t.Fatal(err)
	}
	if got := string(repoGit(t, repo, "log", "-2", "--format=%s")); got != "second\nfirst\n" {
		t.Fatalf("cherry-pick order = %q", got)
	}
	if got := string(repoGit(t, repo, "log", "-1", "--format=%B")); got != "second\n\n" {
		t.Fatalf("cherry-pick message = %q", got)
	}
	wantWorktree(t, repo, "file", "second version")
	if err := repo.Revert(ctx, second, first); err != nil {
		t.Fatal(err)
	}
	if got := string(repoGit(t, repo, "log", "-2", "--format=%s")); got != "Revert \"first\"\nRevert \"second\"\n" {
		t.Fatalf("revert order = %q", got)
	}
	wantWorktree(t, repo, "file", "head file")
}

func TestCherryPickConflict(t *testing.T) {
	repo, fixture := newOperationFixture(t)
	if err := repo.CherryPick(t.Context(), fixture.first, fixture.second); !errors.Is(err, ErrConflicts) {
		t.Fatalf("cherry-pick conflict = %v", err)
	}
	checkPickStop(t, repo, OpCherryPick, "topic first")
	resolveOperationTestFile(t, repo, "first.txt")
	assertOperationConflictAgain(t, repo.Continue(t.Context(), ""))
	checkPickStop(t, repo, OpCherryPick, "topic second")
	if err := repo.Abort(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestPushedAnyTrackingRef(t *testing.T) {
	repo := discardTestRepo(t, "file")
	base := readLastCommit(t, repo).Hash
	tracked := rewriteCommitFile(t, repo, "file", "tracked", "tracked")
	repoGit(t, repo, "update-ref", "refs/remotes/secondary/feature", tracked)
	private := rewriteCommitFile(t, repo, "file", "local", "local")
	repoGit(t, repo, "tag", "stays-local", private)
	revs := []string{base[:10], "HEAD~", "HEAD"}
	got, err := repo.Pushed(t.Context(), revs...)
	want := map[string]bool{revs[0]: true, revs[1]: true, revs[2]: false}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Pushed = %v, %v, want %v", got, err, want)
	}
}

func rewriteCommitFile(t *testing.T, repo *Repo, file, contents, subject string) string {
	t.Helper()
	putGitFile(t, repo, file, contents)
	commitOperationTestFiles(t, repo, subject, file)
	return readLastCommit(t, repo).Hash
}

func assertRewriteFileMissing(t *testing.T, repo *Repo, file string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(repo.Root(), file)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%q should be missing: %v", file, err)
	}
}

func rewriteSubjects(t *testing.T, repo *Repo) string {
	t.Helper()
	return strings.TrimSuffix(string(repoGit(t, repo, "log", "--reverse", "--format=%s")), "\n")
}
