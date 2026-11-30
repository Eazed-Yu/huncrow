package gitx

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDiscardRejectsMetadataAndSubmodulePaths(t *testing.T) {
	git := newTestGit(t)
	root := filepath.Join(t.TempDir(), "repo")
	metadata := filepath.Join(root, "metadata")
	if _, err := git.run(t.Context(), "", commandOptions{}, "init", "--separate-git-dir", metadata, root); err != nil {
		t.Fatal(err)
	}
	repo, err := git.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	repoGit(t, repo, "config", "user.name", "Gitx Author")
	repoGit(t, repo, "config", "user.email", "gitx@example.test")
	if err := repo.Commit(t.Context(), "root", CommitOptions{AllowEmpty: true}); err != nil {
		t.Fatal(err)
	}
	repoGit(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+readLastCommit(t, repo).Hash+",module")
	if err := os.Mkdir(filepath.Join(repo.Root(), "module"), 0o755); err != nil {
		t.Fatal(err)
	}
	putGitFile(t, repo, "module/child", "submodule contents")
	repo.SetTrasher(discardTestTrash(func(name string) error {
		t.Errorf("Trash called for protected path: %s", name)
		return nil
	}))
	for _, name := range []string{".git", "metadata/HEAD", "metadata", "module", "module/child", "../outside"} {
		if _, err := repo.Discard(t.Context(), name); err == nil {
			t.Errorf("Discard accepted protected path %q", name)
		}
	}
	if _, err := os.Stat(filepath.Join(metadata, "HEAD")); err != nil {
		t.Fatal(err)
	}
	wantWorktree(t, repo, "module/child", "submodule contents")
}

func TestDiscardRejectsSymlinkParent(t *testing.T) {
	repo := discardTestRepo(t, "tracked")
	putGitFile(t, repo, "tracked", "working")
	if err := os.Symlink(t.TempDir(), filepath.Join(repo.Root(), "outside")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	if _, err := repo.Discard(t.Context(), "tracked", "outside/child"); err == nil {
		t.Fatal("Discard accepted a symbolic-link parent")
	}
	wantWorktree(t, repo, "tracked", "working")
}
