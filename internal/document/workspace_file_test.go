package document

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Licoy/huncrow/internal/workspace"
)

func TestWorkspaceDocumentScope(t *testing.T) {
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	first, second := filepath.Join(ws.Root(), "first.txt"), filepath.Join(ws.Root(), "second.txt")
	outside := filepath.Join(t.TempDir(), "manual.txt")
	for _, path := range []string{first, second, outside} {
		if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(ws.Root(), "note.txt")
	if err := os.Symlink("first.txt", link); err != nil {
		t.Skip(err)
	}
	file := File{Path: link, Workspace: ws}
	original, err := file.Load(LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Save("updated", UTF8, LF, original.Stamp, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	relink := func(target string) {
		t.Helper()
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	relink("second.txt")
	if _, err := file.Save("changes", UTF8, LF, original.Stamp, SaveOptions{Force: true}); !errors.Is(err, ErrConflict) {
		t.Fatalf("save after link changed target: %v", err)
	}
	relink(outside)
	if _, err := file.Load(LoadOptions{}); !errors.Is(err, workspace.ErrOutsideWorkspace) {
		t.Fatalf("workspace link to external document: %v", err)
	}
	if _, err := file.Save("changes", UTF8, LF, original.Stamp, SaveOptions{Recreate: true}); !errors.Is(err, workspace.ErrOutsideWorkspace) {
		t.Fatalf("recreate after link moved out of scope: %v", err)
	}
	if doc, err := (File{Path: outside}).Load(LoadOptions{}); err != nil || doc.Text != "original" {
		t.Fatalf("explicit external open: %v, %v", doc, err)
	}
}

func TestWorkspaceDocumentRecreate(t *testing.T) {
	t.Run("workspace", func(t *testing.T) { testRecreate(t, true) })
	t.Run("ordinary", func(t *testing.T) { testRecreate(t, false) })
}

func testRecreate(t *testing.T, scoped bool) {
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(ws.Root(), "notes.txt")
	file := File{Path: path}
	if scoped {
		file.Workspace = ws
	}
	stamp, err := file.Save("first", UTF8, LF, Stamp{}, SaveOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Save("occupied", UTF8, LF, Stamp{}, SaveOptions{Force: true}); !errors.Is(err, ErrConflict) {
		t.Fatalf("forced new document on an existing path: %v", err)
	}
	assertContents(t, path, "first")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	opts := SaveOptions{Recreate: true, Force: true}
	if _, err := file.Save("second", UTF8, LF, stamp, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Save("third", UTF8, LF, stamp, opts); !errors.Is(err, ErrConflict) || (scoped && !errors.Is(err, fs.ErrExist)) {
		t.Fatalf("occupied target was not preserved: %v", err)
	}
	assertContents(t, path, "second")
	if runtime.GOOS != "windows" && mustFileMode(t, path).Perm() != 0o600 {
		t.Fatal("recreated file is not private")
	}
}
