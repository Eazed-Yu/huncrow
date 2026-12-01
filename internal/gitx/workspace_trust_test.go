package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTrustedWorkspaceGit(t *testing.T) {
	repo := newTestRepo(t)
	putGitFile(t, repo, "root.txt", "root")
	repoGit(t, repo, "add", ".")
	repoGit(t, repo, "commit", "-m", "initial")
	linked := filepath.Join(t.TempDir(), "linked")
	repoGit(t, repo, "worktree", "add", "-b", "linked", linked)
	sub := filepath.Join(linked, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "note.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := InspectWorkspace(sub)
	if err != nil {
		t.Fatal(err)
	}
	if id.Workspace.Path != filepath.Join(id.Worktree.Path, "sub") || id.GitDir == id.CommonDir ||
		id.CommonDir.Path != repo.CommonDir() {
		t.Fatalf("incorrect scope: %+v", id)
	}
	git := repo.git
	git.Env = append(slices.Clone(git.Env), "GIT_DIR="+repo.GitDir(), "GIT_WORK_TREE="+repo.Root())
	opened, err := git.OpenTrusted(t.Context(), id)
	if err != nil || opened.GitDir() != id.GitDir.Path {
		t.Fatalf("open linked worktree: %v, %v", opened, err)
	}
	out, err := git.ListWorkspaceFiles(t.Context(), id)
	if err != nil || strings.TrimSuffix(string(out), "\x00") != "note.txt" {
		t.Fatalf("list from subfolder: %q, %v", out, err)
	}
	if err := os.Rename(sub, sub+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := opened.run(t.Context(), "status", "--short"); !errors.Is(err, ErrWorkspaceChanged) {
		t.Fatalf("changed workspace should prevent Git status: %v", err)
	}
}
