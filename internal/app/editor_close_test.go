package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/workspace"
)

func TestSaveAndCloseRechecksAllRequestedTabs(t *testing.T) {
	a := makeEditorTab(1, "a", "original a")
	b := makeEditorTab(2, "b", "original b")
	w := setupSplitWorkbench(a, b)
	closed := false
	w.closing = &closeRequest{ids: []int{a.id, b.id}, dirty: []int{a.id}, then: func() { closed = true }}
	a.saving = true
	b.st.Buffer.Set("new edit")
	w.continueClose()
	if w.closing == nil {
		t.Fatal("close did not wait for the outstanding save")
	}
	a.saving = false
	w.continueClose()
	if closed || !w.hasTab(b) || w.confirm == nil || len(w.confirm.dirty) != 1 || w.confirm.dirty[0] != b.id {
		t.Fatal("close must ask about edits to a previously clean tab")
	}
}

func TestCloseCleanTabWaitsForInFlightSave(t *testing.T) {
	tab := makeEditorTab(1, "a", "original")
	w := setupSplitWorkbench(tab)
	tab.saving = true
	w.closeTabs([]int{tab.id})
	if !w.hasTab(tab) || w.closing == nil {
		t.Fatal("close dropped a buffer before the save result was known")
	}
	tab.saving = false
	w.continueClose()
	if w.hasTab(tab) {
		t.Fatal("close did not finish after save")
	}
}

func TestDeletedPreviewIsRetainedAndPromptsOnClose(t *testing.T) {
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	deleted := filepath.Join(ws.Root(), "deleted")
	another := filepath.Join(ws.Root(), "another")
	const lastCopy = "last copy"
	if err := os.WriteFile(deleted, []byte(lastCopy), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(another, []byte("another file"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := New(Options{})
	w.ws = ws
	openPreview := func(path string) *docTab {
		t.Helper()
		tab := w.openFile(path, true)
		if tab == nil || tab.scope != ws || !tab.preview {
			t.Fatalf("%q did not open as a workspace preview", path)
		}
		// Deliver the load result directly because there is no native window in this test.
		before := snapshotReload(tab)
		doc, err := before.file.Load(document.LoadOptions{})
		if err != nil {
			t.Fatal(err)
		}
		w.finishReload(tab, before, loadResult{doc: doc}, false)
		return tab
	}
	tab := openPreview(deleted)
	if err := os.Remove(deleted); err != nil {
		t.Fatal(err)
	}
	before := snapshotReload(tab)
	doc, err := before.file.Load(document.LoadOptions{})
	w.finishReload(tab, before, loadResult{doc: doc, err: err}, true)
	if !tab.deleted || tab.dirty() {
		t.Fatalf("expected a clean deleted preview, got deleted=%t dirty=%t, reload error=%v", tab.deleted, tab.dirty(), err)
	}
	openPreview(another)
	if tab.path != deleted || len(w.tabs) != 2 {
		t.Fatal("opening another file recycled the deleted preview")
	}
	if ids := tabCloseSavedIDs(w.tabs); len(ids) != 1 || ids[0] == tab.id {
		t.Fatal("deleted tab was classified as saved")
	}
	w.closeTabs([]int{tab.id})
	if w.confirm == nil || !w.hasTab(tab) {
		t.Fatal("closing the deleted preview discarded the last copy")
	}
	if tab.st == nil || tab.st.Buffer.String() != lastCopy {
		t.Fatal("the deleted preview lost the file contents")
	}
}

func TestWindowCloseRechecksTabsOpenedWhileWaiting(t *testing.T) {
	a := makeEditorTab(1, "a", "original")
	w := setupSplitWorkbench(a)
	closed := false
	a.saving = true
	w.askCloseWithSave(w.tabIDs(), true, func() { closed = true })
	b := makeEditorTab(2, "b", "disk")
	b.st.Buffer.Set("new edits")
	w.tabs = append(w.tabs, b)
	a.saving = false
	w.continueClose()
	if closed || w.confirm == nil || len(w.confirm.dirty) != 1 || w.confirm.dirty[0] != b.id {
		t.Fatal("window close must ask about newly opened dirty tabs")
	}
}
