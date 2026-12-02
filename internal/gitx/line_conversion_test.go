package gitx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLineOperationsPreserveCRLFConversion(t *testing.T) {
	for _, tt := range []struct {
		name, autocrlf string
		indexedAttrs   bool
	}{
		{name: "core.autocrlf", autocrlf: "true"},
		{name: "nested eol attribute", autocrlf: "false"},
		{name: "indexed eol attribute", autocrlf: "false", indexedAttrs: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := newTestRepo(t)
			repo.SetBackupDir(t.TempDir())
			repoGit(t, repo, "config", "core.autocrlf", tt.autocrlf)
			if err := os.Mkdir(filepath.Join(repo.Root(), "nested"), 0o755); err != nil {
				t.Fatal(err)
			}
			if tt.autocrlf == "false" {
				putGitFile(t, repo, ".gitattributes", "*.txt text eol=lf\n")
				putGitFile(t, repo, "nested/.gitattributes", "subject.txt text eol=crlf\n")
			}
			const name = "nested/subject.txt"
			putGitFile(t, repo, name, "head first\r\nanchor\r\nhead last\r\n")
			repoGit(t, repo, "add", "--", ".")
			repoGit(t, repo, "commit", "-m", "original")
			if tt.indexedAttrs {
				if err := os.Remove(filepath.Join(repo.Root(), "nested", ".gitattributes")); err != nil {
					t.Fatal(err)
				}
			}
			checkCRLFLineOperations(t, repo, name)
		})
	}
}

func checkCRLFLineOperations(t *testing.T, repo *Repo, name string) {
	t.Helper()
	const stagedWorktree = "staged first\r\nanchor\r\nworking last\r\n"
	putGitFile(t, repo, name, stagedWorktree)
	from := lineVersions(t, repo, name)
	if string(from.Index) != "head first\nanchor\nhead last\n" || string(from.Worktree) != stagedWorktree {
		t.Fatalf("initial versions: index %q, worktree %q", from.Index, from.Worktree)
	}
	first := []LineSelection{{OldEnd: 1, NewEnd: 1}}
	if err := repo.StageLines(t.Context(), name, from, first); err != nil {
		t.Fatal(err)
	}
	checkLineDiff(t, repo, name, true, "-head first\n+staged first\n", "working last")
	checkLineDiff(t, repo, name, false, "-head last\n+working last\n", "staged first")
	if got := repoGit(t, repo, "cat-file", "blob", ":"+name); string(got) != "staged first\nanchor\nhead last\n" {
		t.Fatalf("index blob after stage = %q", got)
	}
	wantWorktree(t, repo, name, stagedWorktree)

	const beforeRevert = "working first\r\nanchor\r\nworking last\r\n"
	putGitFile(t, repo, name, beforeRevert)
	undo, err := repo.RevertLines(t.Context(), name, lineVersions(t, repo, name), first)
	if err != nil || undo.Empty() {
		t.Fatalf("RevertLines returned empty undo = %t, error %v", undo.Empty(), err)
	}
	wantWorktree(t, repo, name, stagedWorktree)
	if err := undo.Restore(); err != nil {
		t.Fatal(err)
	}
	wantWorktree(t, repo, name, beforeRevert)
	if err := repo.UnstageLines(t.Context(), name, lineVersions(t, repo, name), first); err != nil {
		t.Fatal(err)
	}
	if got := repoGit(t, repo, "diff", "--cached", "--", name); len(got) != 0 {
		t.Fatalf("cached diff after unstage = %q", got)
	}
	wantWorktree(t, repo, name, beforeRevert)
}

func TestStageLinesDoesNotStoreUnselectedCRLFLines(t *testing.T) {
	repo := newTestRepo(t)
	repoGit(t, repo, "config", "core.autocrlf", "true")
	const name = "partial.txt"
	putGitFile(t, repo, name, "included\r\nexcluded\r\n")
	from := lineVersions(t, repo, name)
	if err := repo.StageLines(t.Context(), name, from, []LineSelection{{NewEnd: 1}}); err != nil {
		t.Fatal(err)
	}
	if got := repoGit(t, repo, "cat-file", "blob", ":"+name); string(got) != "included\n" {
		t.Fatalf("partial index blob = %q", got)
	}
	for _, content := range []string{string(from.Worktree), "included\nexcluded\n"} {
		options := commandOptions{stdin: strings.NewReader(content)}
		oid, err := repo.runWith(t.Context(), options, "hash-object", "--no-filters", "--stdin")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.run(t.Context(), "cat-file", "-e", strings.TrimSpace(string(oid))); !hasExitCode(err, 1) {
			t.Fatalf("expected unselected content %q to be absent from the object store, got %v", content, err)
		}
	}
}

func TestStageLinesKeepsExistingCRLFIndexUnderAutoCRLF(t *testing.T) {
	repo := newTestRepo(t)
	const name = "legacy.txt"
	repoGit(t, repo, "config", "core.autocrlf", "false")
	putGitFile(t, repo, name, "head first\r\nanchor\r\nhead last\r\n")
	repoGit(t, repo, "add", "--", name)
	repoGit(t, repo, "commit", "-m", "legacy CRLF")
	repoGit(t, repo, "config", "core.autocrlf", "true")
	const worktree = "working first\r\nanchor\r\nworking last\r\n"
	putGitFile(t, repo, name, worktree)
	repoGit(t, repo, "add", "--", name)
	if got := repoGit(t, repo, "cat-file", "blob", ":"+name); string(got) != worktree {
		t.Fatalf("ordinary git add did not preserve legacy CRLF: %q", got)
	}
	repoGit(t, repo, "reset", "-q", "HEAD", "--", name)
	from := lineVersions(t, repo, name)
	if err := repo.StageLines(t.Context(), name, from, []LineSelection{{OldEnd: 1, NewEnd: 1}}); err != nil {
		t.Fatal(err)
	}
	if got := repoGit(t, repo, "cat-file", "blob", ":"+name); string(got) != "working first\r\nanchor\r\nhead last\r\n" {
		t.Fatalf("partial legacy index blob = %q", got)
	}
	checkLineDiff(t, repo, name, true, "-head first\r\n+working first\r\n", "working last")
	wantWorktree(t, repo, name, worktree)
}

func TestLineOperationsRejectUnsupportedConversions(t *testing.T) {
	for _, attribute := range []string{"filter=probe", "working-tree-encoding=UTF-16LE", "ident"} {
		t.Run(attribute, func(t *testing.T) {
			repo := newTestRepo(t)
			backupDir := t.TempDir()
			repo.SetBackupDir(backupDir)
			const name = "subject.txt"
			putGitFile(t, repo, name, "head\n")
			repoGit(t, repo, "add", "--", name)
			repoGit(t, repo, "commit", "-m", "original")
			putGitFile(t, repo, name, "staged\n")
			repoGit(t, repo, "add", "--", name)
			putGitFile(t, repo, name, "working\n")
			if attribute == "filter=probe" {
				for _, stage := range []string{"clean", "smudge"} {
					repoGit(t, repo, "config", "filter.probe."+stage, "printf called > "+stage+".marker && cat")
				}
			}
			putGitFile(t, repo, ".gitattributes", name+" "+attribute+"\n")
			checkRejectedLineConversions(t, repo, name)
			if backups, err := os.ReadDir(backupDir); err != nil || len(backups) != 0 {
				t.Errorf("rejected operations created backups: %v, %v", backups, err)
			}
			for _, marker := range []string{"clean.marker", "smudge.marker"} {
				if _, err := os.Stat(filepath.Join(repo.Root(), marker)); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("filter invoked for %s: %v", marker, err)
				}
			}
		})
	}
}

func checkRejectedLineConversions(t *testing.T, repo *Repo, name string) {
	t.Helper()
	from := lineVersions(t, repo, name)
	sel := []LineSelection{{OldEnd: 1, NewEnd: 1}}
	if err := repo.StageLines(t.Context(), name, from, sel); !errors.Is(err, ErrNotLineBased) {
		t.Errorf("StageLines = %v, want ErrNotLineBased", err)
	}
	if err := repo.UnstageLines(t.Context(), name, from, sel); !errors.Is(err, ErrNotLineBased) {
		t.Errorf("UnstageLines = %v, want ErrNotLineBased", err)
	}
	if undo, err := repo.RevertLines(t.Context(), name, from, sel); !errors.Is(err, ErrNotLineBased) || !undo.Empty() {
		t.Errorf("RevertLines returned empty undo = %t, error %v; want no backup and ErrNotLineBased", undo.Empty(), err)
	}
	got := lineVersions(t, repo, name)
	if !got.InIndex || got.Mode != from.Mode || string(got.Index) != "staged\n" {
		t.Errorf("rejected operations changed the index: mode %q, blob %q", got.Mode, got.Index)
	}
	wantWorktree(t, repo, name, "working\n")
}
