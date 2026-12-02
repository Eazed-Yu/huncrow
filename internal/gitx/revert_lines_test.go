package gitx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRevertLinesPartialBackupAndPermissions(t *testing.T) {
	repo := newTestRepo(t)
	repo.SetBackupDir(t.TempDir())
	const name = "tracked"
	putGitFile(t, repo, name, "old first\nanchor\nold last\n")
	repoGit(t, repo, "add", "--", name)
	repoGit(t, repo, "commit", "-m", "original")
	const working = "edited first\nanchor\nedited last\n"
	putGitFile(t, repo, name, working)
	file := filepath.Join(repo.Root(), name)
	if runtime.GOOS != "windows" {
		if err := os.Chmod(file, 0o740); err != nil {
			t.Fatal(err)
		}
	}
	from := lineVersions(t, repo, name)
	undo, err := repo.RevertLines(t.Context(), name, from, []LineSelection{{OldEnd: 1, NewEnd: 1}})
	if err != nil || undo.Empty() {
		t.Fatalf("partial revert = %+v, %v", undo, err)
	}
	wantWorktree(t, repo, name, "old first\nanchor\nedited last\n")
	if current := lineVersions(t, repo, name); string(current.Index) != string(from.Index) {
		t.Fatalf("revert changed index: %+v", current)
	}
	checkRevertMode(t, file)
	backups, err := reopenDiscardRepo(t, repo).ListDiscardBackups()
	if err != nil || len(backups) != 1 || len(backups[0].Files) != 1 || backups[0].Files[0].Unverified {
		t.Fatalf("persistent line backups = %+v, %v", backups, err)
	}
	backup := backups[0].Files[0]
	saved, err := os.ReadFile(backup.BackupPath)
	if err != nil || backup.Path != name || string(saved) != working {
		t.Fatalf("backup bytes = %q, %v, path %q", saved, err, backup.Path)
	}
	if err := undo.Restore(); err != nil {
		t.Fatal(err)
	}
	wantWorktree(t, repo, name, working)
	checkRevertMode(t, file)
	if !undo.Empty() {
		t.Fatal("backup remains after restoring")
	}
	if backups, err := repo.ListDiscardBackups(); err != nil || len(backups) != 0 {
		t.Fatalf("line backups after restoring = %+v, %v", backups, err)
	}
}

func checkRevertMode(t *testing.T, name string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o740 {
		t.Fatalf("mode after line operation = %o, want 740", info.Mode().Perm())
	}
}

func TestRevertLinesRejectsStaleAndProtectsNewEdits(t *testing.T) {
	repo := discardTestRepo(t, "tracked")
	from := lineVersions(t, repo, "tracked")
	sel := []LineSelection{{OldEnd: 1, NewEnd: 1}}
	putGitFile(t, repo, "tracked", "working before revert")
	if undo, err := repo.RevertLines(t.Context(), "tracked", from, sel); !undo.Empty() || !errors.Is(err, ErrChanged) {
		t.Fatalf("revert against stale worktree = %+v, %v", undo, err)
	}
	if backups, err := repo.ListDiscardBackups(); err != nil || len(backups) != 0 {
		t.Fatalf("stale operation left backups = %+v, %v", backups, err)
	}
	undo, err := repo.RevertLines(t.Context(), "tracked", lineVersions(t, repo, "tracked"), sel)
	if err != nil {
		t.Fatal(err)
	}
	putGitFile(t, repo, "tracked", "new edits after revert")
	if err := undo.Restore(); err == nil || undo.Empty() {
		t.Fatalf("restoring over new edits = %v", err)
	}
	wantWorktree(t, repo, "tracked", "new edits after revert")
}

func TestRevertLinesRejectsReplacementDirectory(t *testing.T) {
	repo := discardTestRepo(t, "tracked")
	putGitFile(t, repo, "tracked", "was edited")
	from := lineVersions(t, repo, "tracked")
	file := filepath.Join(repo.Root(), "tracked")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0o755); err != nil {
		t.Fatal(err)
	}
	putGitFile(t, repo, "tracked/child", "untouched")
	undo, err := repo.RevertLines(t.Context(), "tracked", from, []LineSelection{{OldEnd: 1, NewEnd: 1}})
	if !errors.Is(err, ErrChanged) || !errors.Is(err, errNonLineFile) || !undo.Empty() {
		t.Fatalf("reverting a stale file replaced with a directory = %+v, %v", undo, err)
	}
	if backups, err := repo.ListDiscardBackups(); err != nil || len(backups) != 0 {
		t.Fatalf("stale operation left backups = %+v, %v", backups, err)
	}
	wantWorktree(t, repo, "tracked/child", "untouched")
}

func TestRevertLinesMissingBeforeAndAfter(t *testing.T) {
	repo := discardTestRepo(t)
	const name = "nested/tracked"
	parent := filepath.Join(repo.Root(), "nested")
	if err := os.Mkdir(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	putGitFile(t, repo, name, "first\nsecond\n")
	repoGit(t, repo, "add", "--", name)
	repoGit(t, repo, "commit", "-m", "add nested file")
	if err := os.Remove(filepath.Join(repo.Root(), name)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(parent); err != nil {
		t.Fatal(err)
	}
	from := lineVersions(t, repo, name)
	undo, err := repo.RevertLines(t.Context(), name, from, []LineSelection{{OldStart: 1, OldEnd: 2}})
	if err != nil {
		t.Fatal(err)
	}
	wantWorktree(t, repo, name, "second\n")
	if err := undo.Restore(); err != nil {
		t.Fatal(err)
	}
	if got := lineVersions(t, repo, name); got.InWorktree || !got.InIndex {
		t.Fatalf("undo of worktree recreation = %+v", got)
	}

	putGitFile(t, repo, "untracked", "one\ntwo\n")
	from = lineVersions(t, repo, "untracked")
	undo, err = repo.RevertLines(t.Context(), "untracked", from, []LineSelection{{NewEnd: 2}})
	if err != nil {
		t.Fatal(err)
	}
	if got := lineVersions(t, repo, "untracked"); got.InWorktree || got.InIndex {
		t.Fatalf("revert of working tree addition = %+v", got)
	}
	if err := undo.Restore(); err != nil {
		t.Fatal(err)
	}
	wantWorktree(t, repo, "untracked", "one\ntwo\n")
}

func TestLineOperationsPreserveSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses symlink targets with LF characters")
	}
	repo := discardTestRepo(t)
	const name = "link"
	leaf := filepath.Join(repo.Root(), name)
	outside := t.TempDir()
	oldPrefix, newPrefix := filepath.Join(outside, "old"), filepath.Join(outside, "new")
	original := oldPrefix + "\noriginal"
	working := newPrefix + "\nworking"
	for _, target := range []string{original, working} {
		if err := os.WriteFile(target, []byte("outside remains intact"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(original, leaf); err != nil {
		t.Fatal(err)
	}
	from := lineVersions(t, repo, name)
	if from.InIndex || string(from.Worktree) != original {
		t.Fatalf("untracked symbolic link = %+v", from)
	}
	if err := repo.StageLines(t.Context(), name, from, []LineSelection{{NewEnd: 2}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(leaf); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(working, leaf); err != nil {
		t.Fatal(err)
	}
	second := []LineSelection{{OldStart: 1, OldEnd: 2, NewStart: 1, NewEnd: 2}}
	if err := repo.StageLines(t.Context(), name, lineVersions(t, repo, name), second); err != nil {
		t.Fatal(err)
	}
	from = lineVersions(t, repo, name)
	wantLink := oldPrefix + "\nworking"
	if from.Mode != "120000" || string(from.Index) != wantLink || string(from.Worktree) != working {
		t.Fatalf("partial staging of symbolic link = %+v", from)
	}
	undo, err := repo.RevertLines(t.Context(), name, from, []LineSelection{{OldEnd: 1, NewEnd: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(leaf); err != nil || target != wantLink {
		t.Fatalf("target after revert = %q, %v", target, err)
	}
	if err := undo.Restore(); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(leaf); err != nil || target != working {
		t.Fatalf("target after restore = %q, %v", target, err)
	}
	for _, target := range []string{original, working} {
		data, err := os.ReadFile(target)
		if err != nil || string(data) != "outside remains intact" {
			t.Fatalf("external file = %q, %v", data, err)
		}
	}
	if _, err := os.Stat(wantLink); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("revert created a file outside the repository: %v", err)
	}
}
