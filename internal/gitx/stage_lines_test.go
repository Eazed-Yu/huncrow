package gitx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestStageLinesPartial(t *testing.T) {
	repo := newTestRepo(t)
	const name = "-file,with,commas"
	putGitFile(t, repo, name, "head first\nanchor\nhead last\n")
	repoGit(t, repo, "add", "--", name)
	repoGit(t, repo, "commit", "-m", "original")
	const worktree = "stage first\nanchor\nworking last\n"
	putGitFile(t, repo, name, worktree)

	from := lineVersions(t, repo, name)
	if err := repo.StageLines(t.Context(), name, from, []LineSelection{{OldEnd: 1, NewEnd: 1}}); err != nil {
		t.Fatal(err)
	}
	checkLineDiff(t, repo, name, true, "-head first\n+stage first\n", "working last")
	checkLineDiff(t, repo, name, false, "-head last\n+working last\n", "+stage first")
	wantWorktree(t, repo, name, worktree)

	if err := repo.StageLines(t.Context(), name, from, []LineSelection{{OldStart: 2, OldEnd: 3}}); !errors.Is(err, ErrChanged) {
		t.Fatalf("staging against previous index = %v", err)
	}
	checkLineDiff(t, repo, name, true, "-head first\n+stage first\n", "working last")
}

func checkLineDiff(t *testing.T, repo *Repo, name string, cached bool, want, unwanted string) {
	t.Helper()
	args := []string{"diff", "-U0"}
	if cached {
		args = append(args, "--cached")
	}
	diff := string(repoGit(t, repo, append(args, "--", name)...))
	if !strings.Contains(diff, want) || strings.Contains(diff, unwanted) {
		t.Fatalf("diff cached=%t = %q, want %q and no %q", cached, diff, want, unwanted)
	}
}

func TestStageLinesRawNewFile(t *testing.T) {
	repo := newTestRepo(t)
	const name = "script.txt"
	putGitFile(t, repo, ".gitattributes", "*.txt -text\n")
	const content = "first\r\nsecond\r\nthird\r\n"
	putGitFile(t, repo, name, content)
	wantMode := "100644"
	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(repo.Root(), name), 0o744); err != nil {
			t.Fatal(err)
		}
		wantMode = "100755"
	}
	from := lineVersions(t, repo, name)
	sel := []LineSelection{{NewStart: 1, NewEnd: 2}}
	if err := repo.StageLines(t.Context(), name, from, sel); err != nil {
		t.Fatal(err)
	}
	got := lineVersions(t, repo, name)
	if got.InHead || !got.InIndex || got.Mode != wantMode || string(got.Index) != "second\r\n" {
		t.Fatalf("partial staged addition = %+v", got)
	}
	wantWorktree(t, repo, name, content)
	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(repo.Root(), name), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := repo.StageLines(t.Context(), name, got, []LineSelection{{NewEnd: 1}}); err != nil {
			t.Fatal(err)
		}
		got = lineVersions(t, repo, name)
		if got.Mode != "100755" || string(got.Index) != "first\r\nsecond\r\n" {
			t.Fatalf("existing index mode not retained = %+v", got)
		}
	}
}

func TestStageLinesSkipsHooks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test hook is a POSIX script")
	}
	repo := newTestRepo(t)
	for _, name := range []string{"post-index-change", "fsmonitor"} {
		hook := filepath.Join(repo.GitDir(), "hooks", name)
		script := "#!/bin/sh\nprintf executed > " + name + ".marker\nexit 1\n"
		if err := os.WriteFile(hook, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	repoGit(t, repo, "config", "core.fsmonitor", ".git/hooks/fsmonitor")
	putGitFile(t, repo, "probe", "exercise hooks")
	repoGit(t, repo, "add", "--", "probe")
	for _, name := range []string{"post-index-change.marker", "fsmonitor.marker"} {
		if err := os.Remove(filepath.Join(repo.Root(), name)); err != nil {
			t.Fatalf("ordinary git add did not exercise %s: %v", name, err)
		}
	}
	repoGit(t, repo, "config", "core.autocrlf", "true")
	putGitFile(t, repo, "partial", "first\r\nsecond\r\n")
	from := lineVersions(t, repo, "partial")
	if err := repo.StageLines(t.Context(), "partial", from, []LineSelection{{NewEnd: 1}}); err != nil {
		t.Fatal(err)
	}
	from = lineVersions(t, repo, "partial")
	if string(from.Index) != "first\n" {
		t.Errorf("converted staged content = %q, want %q", from.Index, "first\n")
	}
	if err := repo.UnstageLines(t.Context(), "partial", from, []LineSelection{{NewEnd: 1}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"post-index-change.marker", "fsmonitor.marker"} {
		if _, err := os.Stat(filepath.Join(repo.Root(), name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("line operations triggered %s: %v", name, err)
		}
	}
}

func TestStageLinesRejectsStaleAndBinary(t *testing.T) {
	repo := discardTestRepo(t, "tracked")
	from := lineVersions(t, repo, "tracked")
	sel := []LineSelection{{OldEnd: 1, NewEnd: 1}}
	putGitFile(t, repo, "tracked", "changed")
	if err := repo.StageLines(t.Context(), "tracked", from, sel); !errors.Is(err, ErrChanged) {
		t.Fatalf("staging against previous worktree = %v", err)
	}
	for _, contents := range []string{"a\x00b", "\xff\xfe", "\xfe\xff"} {
		putGitFile(t, repo, "tracked", contents)
		current := lineVersions(t, repo, "tracked")
		if err := repo.StageLines(t.Context(), "tracked", current, sel); !errors.Is(err, ErrNotLineBased) {
			t.Fatalf("staging binary %x = %v", contents, err)
		}
		got := lineVersions(t, repo, "tracked")
		if string(got.Index) != string(from.Index) || string(got.Worktree) != contents {
			t.Fatalf("rejected stage changed file = %+v", got)
		}
	}
}

func TestStageLinesEmptyAndDeletion(t *testing.T) {
	repo := discardTestRepo(t, "tracked")
	putGitFile(t, repo, "empty", "")
	from := lineVersions(t, repo, "empty")
	if err := repo.StageLines(t.Context(), "empty", from, []LineSelection{{NewEnd: 1}}); err != nil {
		t.Fatal(err)
	}
	if got := lineVersions(t, repo, "empty"); got.InIndex {
		t.Fatalf("staging unchanged bytes added empty file: %+v", got)
	}
	if err := os.Remove(filepath.Join(repo.Root(), "tracked")); err != nil {
		t.Fatal(err)
	}
	from = lineVersions(t, repo, "tracked")
	if err := repo.StageLines(t.Context(), "tracked", from, []LineSelection{{OldEnd: 1}}); err != nil {
		t.Fatal(err)
	}
	if got := lineVersions(t, repo, "tracked"); !got.InHead || got.InIndex || got.InWorktree {
		t.Fatalf("staged deletion = %+v", got)
	}
	if err := repo.UnstageLines(t.Context(), "tracked", lineVersions(t, repo, "tracked"), []LineSelection{{OldEnd: 1}}); err != nil {
		t.Fatal(err)
	}
	if got := lineVersions(t, repo, "tracked"); !got.InIndex || got.InWorktree || got.Mode != from.Mode || string(got.Index) != string(from.Head) {
		t.Fatalf("unstaged deletion = %+v", got)
	}
}

func TestUnstageLinesPartialAndNewFile(t *testing.T) {
	repo := newTestRepo(t)
	putGitFile(t, repo, "existing", "old first\nanchor\nold last\n")
	repoGit(t, repo, "add", "--", "existing")
	repoGit(t, repo, "commit", "-m", "original")
	const newContent = "new first\nanchor\nnew last\n"
	putGitFile(t, repo, "existing", newContent)
	putGitFile(t, repo, "added", "first\nsecond\n")
	putGitFile(t, repo, "empty", "")
	repoGit(t, repo, "add", "--", "existing", "added", "empty")

	from := lineVersions(t, repo, "existing")
	if err := repo.UnstageLines(t.Context(), "existing", from, []LineSelection{{OldEnd: 1, NewEnd: 1}}); err != nil {
		t.Fatal(err)
	}
	checkLineDiff(t, repo, "existing", true, "-old last\n+new last\n", "+new first")
	wantWorktree(t, repo, "existing", newContent)

	from = lineVersions(t, repo, "added")
	if err := repo.UnstageLines(t.Context(), "added", from, []LineSelection{{NewEnd: 1}}); err != nil {
		t.Fatal(err)
	}
	from = lineVersions(t, repo, "added")
	if !from.InIndex || string(from.Index) != "second\n" {
		t.Fatalf("partially unstaged new file = %+v", from)
	}
	if err := repo.UnstageLines(t.Context(), "added", from, []LineSelection{{NewEnd: 1}}); err != nil {
		t.Fatal(err)
	}
	if err := repo.UnstageLines(t.Context(), "empty", lineVersions(t, repo, "empty"), []LineSelection{{}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"added", "empty"} {
		if got := lineVersions(t, repo, name); got.InIndex || !got.InWorktree {
			t.Fatalf("fully unstaged %q = %+v", name, got)
		}
	}
}

func TestUnstageLinesRejectsStaleHead(t *testing.T) {
	repo := discardTestRepo(t, "tracked")
	putGitFile(t, repo, "tracked", "stage this")
	repoGit(t, repo, "add", "--", "tracked")
	from := lineVersions(t, repo, "tracked")
	repoGit(t, repo, "commit", "-m", "advance HEAD")
	if err := repo.UnstageLines(t.Context(), "tracked", from, []LineSelection{{OldEnd: 1, NewEnd: 1}}); !errors.Is(err, ErrChanged) {
		t.Fatalf("unstaging against previous HEAD = %v", err)
	}
	if got := lineVersions(t, repo, "tracked"); string(got.Index) != "stage this" {
		t.Fatalf("unstaging with stale HEAD changed index: %+v", got)
	}
}
