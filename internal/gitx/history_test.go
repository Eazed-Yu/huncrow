package gitx

import (
	"errors"
	"io/fs"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestLineHistoryAcrossRename(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	old, rel := "old [1].txt", "new [2].txt"
	if runtime.GOOS != "windows" {
		old, rel = "old\n[1].txt", ":(literal) new [2].txt"
	}
	putGitFile(t, repo, old, "one\ntwo\nthree\n")
	root := historyFixtureCommit(t, repo, "", "initial", "")
	repoGit(t, repo, "mv", "--", old, rel)
	historyFixtureCommit(t, repo, "", "rename only", "")
	putGitFile(t, repo, rel, "one\nSECOND\nthree\n")
	edit := historyFixtureCommit(t, repo, "", "edit line two", "")
	putGitFile(t, repo, rel, "one\nSECOND\nTHIRD\n")
	historyFixtureCommit(t, repo, "", "edit line three", "")

	history, err := repo.LineHistory(ctx, rel, 1, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	requireHistoryHashes(t, history, edit, root)
	if history[0].Path != rel || history[1].Path != old {
		t.Fatalf("historical paths = %q and %q, want %q and %q", history[0].Path, history[1].Path, rel, old)
	}
	top, err := repo.LineHistory(ctx, rel, 1, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	requireHistoryHashes(t, top, edit)
	if _, err := repo.LineHistory(ctx, old, 0, 1, 5); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("LineHistory for missing path: %v", err)
	}
	if _, err := repo.LineHistory(ctx, rel, 3, 3, 0); err == nil {
		t.Fatal("LineHistory accepted empty range")
	}
}

func TestLineHistoryMergeResolution(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	const rel = "file.txt"
	putGitFile(t, repo, rel, "original\nsecond line\n")
	root := historyFixtureCommit(t, repo, "", "initial", "")

	repoGit(t, repo, "checkout", "-b", "topic")
	putGitFile(t, repo, rel, "side\nsecond line\n")
	side := historyFixtureCommit(t, repo, "", "side version", "")
	repoGit(t, repo, "checkout", "main")
	putGitFile(t, repo, rel, "main\nsecond line\n")
	main := historyFixtureCommit(t, repo, "", "main version", "")
	if _, err := repo.run(ctx, "merge", "--no-ff", "topic"); !hasExitCode(err, 1) {
		t.Fatalf("expected merge conflict, got %v", err)
	}
	putGitFile(t, repo, rel, "resolved\nsecond line\n")
	merge := historyFixtureCommit(t, repo, "", "resolve manual merge", "")
	history, err := repo.LineHistory(ctx, rel, 0, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	requireHistoryHashes(t, history, merge, side, main, root)
	for _, commit := range history {
		if commit.Path != rel {
			t.Errorf("path for %s = %q, want %q", commit.Hash, commit.Path, rel)
		}
	}
}

func TestLineHistoryMergeAcrossRename(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	const old, rel = "old.txt", "renamed.txt"
	unchanged := strings.Repeat("same\n", 10)
	putGitFile(t, repo, old, "initial\n"+unchanged)
	root := historyFixtureCommit(t, repo, "", "initial", "")
	repoGit(t, repo, "checkout", "-b", "topic")
	repoGit(t, repo, "mv", "--", old, rel)
	putGitFile(t, repo, rel, "side\n"+unchanged)
	side := historyFixtureCommit(t, repo, "", "side rename and edit", "")
	putGitFile(t, repo, rel, "side continued\n"+unchanged)
	sideLater := historyFixtureCommit(t, repo, "", "side edit after rename", "")
	repoGit(t, repo, "checkout", "main")
	putGitFile(t, repo, old, "main\n"+unchanged)
	main := historyFixtureCommit(t, repo, "", "main version", "")
	if _, err := repo.run(ctx, "merge", "--no-ff", "topic"); !hasExitCode(err, 1) {
		t.Fatalf("expected merge conflict, got %v", err)
	}
	putGitFile(t, repo, rel, "resolved\n"+unchanged)
	merge := historyFixtureCommit(t, repo, "", "resolve rename merge", "")

	history, err := repo.LineHistory(ctx, rel, 0, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	requireHistoryHashes(t, history, merge, sideLater, side, main, root)
	want := []string{rel, rel, rel, old, old}
	for i, commit := range history {
		if commit.Path != want[i] {
			t.Errorf("path for %s (%s) = %q, want %q", commit.Hash, commit.Subject, commit.Path, want[i])
		}
	}
}

func TestDiffFilesBranchesAndWorktree(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	before, after := "before [1].txt", "after [2].txt"
	if runtime.GOOS != "windows" {
		before, after = "before\t[1].txt", "after\né[2].txt"
	}
	putGitFile(t, repo, before, "stable data through the rename\n")
	putGitFile(t, repo, "other.txt", "initial content\n")
	historyFixtureCommit(t, repo, "", "initial", "")
	repoGit(t, repo, "checkout", "-b", "renamed")
	repoGit(t, repo, "mv", "--", before, after)
	historyFixtureCommit(t, repo, "", "rename", "")
	files, err := repo.DiffFiles(ctx, "main", "renamed")
	want := []CommitFile{{Path: after, OrigPath: before, Status: 'R'}}
	if err != nil || !slices.Equal(files, want) {
		t.Fatalf("branch diff = %+v, %v; want %+v", files, err, want)
	}

	repoGit(t, repo, "checkout", "main")
	repoGit(t, repo, "mv", "--", before, after)
	putGitFile(t, repo, "other.txt", "unstaged change\n")
	putGitFile(t, repo, "untracked.txt", "untracked content\n")
	files, err = repo.DiffFiles(ctx, "main", "")
	want = append(want, CommitFile{Path: "other.txt", Status: 'M'})
	if err != nil || !slices.Equal(files, want) {
		t.Fatalf("worktree diff = %+v, %v; want %+v", files, err, want)
	}
}
