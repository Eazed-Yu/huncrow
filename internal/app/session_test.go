package app

import (
	"testing"
	"testing/synctest"

	"github.com/Licoy/huncrow/internal/session"
)

func TestShutdownPersistsRecentWorkspace(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		w := New(Options{StateDir: dir})
		w.noteWorkspaceOpened(root)
		w.shutdown()

		entries := session.Recent(dir)
		if len(entries) != 1 || entries[0].Path != root || entries[0].Missing {
			t.Fatalf("recent workspaces after shutdown = %+v; want %q", entries, root)
		}
	})
}
