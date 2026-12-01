package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscardBackupPersistsAcrossReopen(t *testing.T) {
	repo := discardTestRepo(t, "tracked", "another")
	for _, name := range []string{"tracked", "another"} {
		putGitFile(t, repo, name, "working "+name)
	}
	putGitFile(t, repo, "untracked", "keep")
	refused := errors.New("platform refused trash")
	repo.SetTrasher(discardTestTrash(func(string) error { return refused }))
	if _, err := repo.Discard(t.Context(), "tracked", "another", "untracked"); !errors.Is(err, refused) ||
		!strings.Contains(err.Error(), repo.backupDir) {
		t.Fatalf("partial discard did not report recovery directory: %v", err)
	}
	reopened := reopenDiscardRepo(t, repo)
	found, err := reopened.ListDiscardBackups()
	if err != nil || len(found) != 1 || len(found[0].Files) != 2 {
		t.Fatalf("reopened backups = %+v, %v", found, err)
	}

	override := []byte("new! tracked")
	working := filepath.Join(repo.root, "tracked")
	info, err := os.Stat(working)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(working, override, info.Mode()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(working, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := reopened.RestoreDiscardBackup(found[0].ID); err == nil || !strings.Contains(err.Error(), "changed file") {
		t.Fatalf("restore did not report conflict: %v", err)
	}
	wantWorktree(t, repo, "tracked", string(override))
	wantWorktree(t, repo, "another", "working another")
	wantWorktree(t, repo, "untracked", "keep")

	reopened = reopenDiscardRepo(t, repo)
	left, err := reopened.ListDiscardBackups()
	if err != nil || len(left) != 1 || len(left[0].Files) != 1 || left[0].Files[0].Path != "tracked" {
		t.Fatalf("backups after partial restore = %+v, %v", left, err)
	}
	if data, err := os.ReadFile(left[0].Files[0].BackupPath); err != nil || string(data) != "working tracked" {
		t.Fatalf("backup bytes = %q, %v", data, err)
	}
	if err := os.Remove(working); err != nil {
		t.Fatal(err)
	}
	if err := reopened.RestoreDiscardBackup(left[0].ID); err != nil {
		t.Fatal(err)
	}
	wantWorktree(t, repo, "tracked", "working tracked")
	if left, err := reopened.ListDiscardBackups(); err != nil || len(left) != 0 {
		t.Fatalf("backups after restore = %+v, %v", left, err)
	}
}

func TestDiscardBackupInterruptedOperationRetainsManualRecovery(t *testing.T) {
	repo := discardTestRepo(t, "first", "second")
	putGitFile(t, repo, "first", "working first")
	putGitFile(t, repo, "second", "working second")
	if _, err := repo.Discard(t.Context(), "first", "second"); err != nil {
		t.Fatal(err)
	}
	found, err := repo.ListDiscardBackups()
	if err != nil || len(found) != 1 || len(found[0].Files) != 2 {
		t.Fatalf("backups = %+v, %v", found, err)
	}
	dir := found[0].Directory
	manifest, err := readDiscardManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Backups[0].After = nil // Simulates interruption before checkpoint.
	state := discardUndo{repo: repo, dir: dir}
	if err := state.saveManifest(manifest.Backups); err != nil {
		t.Fatal(err)
	}
	reopened := reopenDiscardRepo(t, repo)
	if err := reopened.RestoreDiscardBackup(found[0].ID); err == nil {
		t.Fatal("restore overwrote a file with an unverified state")
	}
	wantWorktree(t, repo, "first", "head first")
	wantWorktree(t, repo, "second", "working second")
	left, err := reopened.ListDiscardBackups()
	if err != nil || len(left) != 1 || len(left[0].Files) != 1 || !left[0].Files[0].Unverified {
		t.Fatalf("unverified backup = %+v, %v", left, err)
	}
	if data, err := os.ReadFile(left[0].Files[0].BackupPath); err != nil || string(data) != "working first" {
		t.Fatalf("unverified backup bytes = %q, %v", data, err)
	}
}

func reopenDiscardRepo(t *testing.T, repo *Repo) *Repo {
	t.Helper()
	reopened, err := repo.git.Open(repo.Root())
	if err != nil {
		t.Fatal(err)
	}
	reopened.SetBackupDir(repo.backupDir)
	return reopened
}
