package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lineVersions(t *testing.T, repo *Repo, rel string) FileVersions {
	t.Helper()
	versions, err := repo.FileVersions(t.Context(), rel)
	if err != nil {
		t.Fatal(err)
	}
	return versions
}

func TestFileVersionsPresence(t *testing.T) {
	repo := newTestRepo(t)
	const name = "-file,with,commas"
	missing := lineVersions(t, repo, name)
	if missing.InHead || missing.InIndex || missing.InWorktree ||
		missing.Head != nil || missing.Index != nil || missing.Worktree != nil || missing.Mode != "" {
		t.Fatalf("missing file = %+v", missing)
	}
	putGitFile(t, repo, name, "")
	empty := lineVersions(t, repo, name)
	if empty.InHead || empty.InIndex || !empty.InWorktree || empty.Worktree == nil {
		t.Fatalf("untracked empty file = %+v", empty)
	}
	repoGit(t, repo, "add", "--", name)
	empty = lineVersions(t, repo, name)
	if empty.InHead || !empty.InIndex || !empty.InWorktree || empty.Index == nil || empty.Mode != "100644" {
		t.Fatalf("staged empty file = %+v", empty)
	}
	repoGit(t, repo, "commit", "-m", "empty file")
	putGitFile(t, repo, name, "in index")
	repoGit(t, repo, "add", "--", name)
	putGitFile(t, repo, name, "in worktree")
	versions := lineVersions(t, repo, name)
	if !versions.InHead || !versions.InIndex || !versions.InWorktree ||
		versions.Head == nil || len(versions.Head) != 0 ||
		string(versions.Index) != "in index" || string(versions.Worktree) != "in worktree" {
		t.Fatalf("file versions = %+v", versions)
	}
}

func TestFileVersionsRejectsNonFiles(t *testing.T) {
	repo := discardTestRepo(t, "tracked")
	repoGit(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+readLastCommit(t, repo).Hash+",module")
	for _, name := range []string{"folder", "module"} {
		if err := os.Mkdir(filepath.Join(repo.Root(), name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	putGitFile(t, repo, "module/child", "never read from the submodule")
	for _, name := range []string{"folder", "module", "module/child", "../wrong", "folder/../tracked", "folder//wrong", ".", ".git/HEAD"} {
		if _, err := repo.FileVersions(t.Context(), name); err == nil {
			t.Errorf("FileVersions accepted %q", name)
		}
	}
	repoGit(t, repo, "commit", "-m", "submodule")
	repoGit(t, repo, "update-index", "--force-remove", "--", "module")
	if _, err := repo.FileVersions(t.Context(), "module/child"); err == nil {
		t.Error("FileVersions accepted a child of a submodule still present in HEAD")
	}
}

func TestFileVersionsConflictMakesSnapshotStale(t *testing.T) {
	repo := discardTestRepo(t, "tracked")
	from := lineVersions(t, repo, "tracked")
	oid := strings.TrimSpace(string(repoGit(t, repo, "rev-parse", ":tracked")))
	stages := "0 " + strings.Repeat("0", len(oid)) + "\ttracked\n100644 " + oid + " 2\ttracked\n"
	opts := commandOptions{stdin: strings.NewReader(stages)}
	if _, err := repo.runWith(t.Context(), opts, "update-index", "--index-info"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FileVersions(t.Context(), "tracked"); !errors.Is(err, errUnmergedFile) {
		t.Fatalf("reading conflicted index = %v", err)
	}
	if err := repo.StageLines(t.Context(), "tracked", from, nil); !errors.Is(err, ErrChanged) || !errors.Is(err, errUnmergedFile) {
		t.Fatalf("staging with conflicted index = %v", err)
	}
}
