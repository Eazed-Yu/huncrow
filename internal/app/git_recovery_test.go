package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Licoy/huncrow/internal/gitx"
)

func TestGitRecoveryKeepsManualEntriesVisible(t *testing.T) {
	root, backups := t.TempDir(), t.TempDir()
	entry := describeGitBackup(root, gitx.DiscardBackup{
		ID: "record", Directory: backups,
		Files: []gitx.DiscardBackupFile{
			{Path: "edited.txt", Unverified: true},
			{Path: "nested/restorable.txt"},
		},
	})
	if entry.unverified != 1 || entry.backupPath != backups || entry.id != "record" || len(entry.paths) != 2 ||
		entry.paths[1] != filepath.Join(root, "nested", "restorable.txt") {
		t.Fatalf("incorrect recovery entry: %+v", entry)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := entry.restore(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("closed workspace should not start restore: %v", err)
	}
}
