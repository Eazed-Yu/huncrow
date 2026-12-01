package workspace_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Licoy/huncrow/internal/recovery"
	"github.com/Licoy/huncrow/internal/workspace"
)

func TestWorkspaceWindowsTrashRecoversFilesAndDirectories(t *testing.T) {
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", base)
	platform := &recordingTrasher{}
	w := fileWorkspace(t, workspace.Options{Trasher: platform})
	writeWorkspaceFile(t, w.Root(), "file.txt", "file contents")
	workspaceRequire(t, os.Mkdir(filepath.Join(w.Root(), "folder"), 0o700))
	writeWorkspaceFile(t, w.Root(), "folder/child.txt", "child contents")
	err := w.Trash([]string{"file.txt", "file.txt", "folder"})
	workspaceExpect(t, err, fs.ErrNotExist)
	if !strings.Contains(err.Error(), "Huncrow-Recovery") || len(platform.paths) != 0 {
		t.Fatalf("partial trash = %v, platform calls = %v", err, platform.paths)
	}
	items, err := recovery.List(w.Root())
	workspaceRequire(t, err)
	if len(items) != 2 {
		t.Fatalf("recoverable entries = %+v", items)
	}
	for _, item := range items {
		workspaceRequire(t, recovery.Restore(w.Root(), item.ID))
	}
	workspaceFileContents(t, filepath.Join(w.Root(), "file.txt"), "file contents")
	workspaceFileContents(t, filepath.Join(w.Root(), "folder", "child.txt"), "child contents")
}
