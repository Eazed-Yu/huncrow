package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Licoy/huncrow/internal/document"
)

func TestSaveAsCreatesNewFileAndKeepsNewerEdits(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "original.txt")
	copyPath := filepath.Join(dir, "copy.txt")
	if err := os.WriteFile(original, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	tab := makeEditorTab(1, original, "original")
	w := setupSplitWorkbench(tab)
	w.splitTab(tab.id)
	peer := w.groupTabs(1)[0]
	buffer := tab.st.Buffer
	buffer.Set("draft")
	result := w.prepareSave(tab, snapshotReload(tab))
	blocked := result.write(original, document.Stamp{}, document.SaveOptions{})
	if !errors.Is(blocked.err, document.ErrConflict) {
		t.Fatalf("existing destination was not rejected: %v", blocked.err)
	}
	created := result.write(copyPath, document.Stamp{}, document.SaveOptions{})
	if created.err != nil {
		t.Fatal(created.err)
	}
	buffer.Set("newer draft")
	w.savedAs(tab, copyPath, created)
	for _, view := range []*docTab{tab, peer} {
		if view.path != copyPath || !view.dirty() || view.st.Buffer.String() != "newer draft" {
			t.Fatalf("Save As lost the current edit or split identity: path=%q dirty=%t", view.path, view.dirty())
		}
	}
	for path, want := range map[string]string{original: "original", copyPath: "draft"} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("%q = %q, %v; want %q", path, got, err, want)
		}
	}
}
