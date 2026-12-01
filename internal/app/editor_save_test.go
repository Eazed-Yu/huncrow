package app

import (
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/Licoy/huncrow/internal/document"
)

func TestSharedSaveSerializesAndPreservesNewMetadata(t *testing.T) {
	first := makeEditorTab(1, filepath.Join(t.TempDir(), "shared"), "text")
	first.enc, first.eol = document.UTF8, document.LF
	first.savedEnc, first.savedEOL = first.enc, first.eol
	w := setupSplitWorkbench(first)
	w.splitTab(first.id)
	peer := w.groupTabs(1)[0]

	first.saving = true
	before := snapshotReload(first)
	w.setTabEOL(peer, document.CRLF)
	w.save(peer)
	if peer.saving {
		t.Fatal("the second view started another save for the same buffer")
	}
	if first.eol != document.CRLF || !first.metaDirty || !peer.metaDirty {
		t.Fatal("editing metadata in one view must update the shared document")
	}

	w.saved(first, saveResult{before: before, text: "text", written: "text", enc: document.UTF8, eol: document.LF, stamp: document.Stamp{Size: 4}})
	for _, tab := range []*docTab{first, peer} {
		if tab.savedEOL != document.LF || tab.eol != document.CRLF || !tab.metaDirty {
			t.Fatalf("tab %d lost newer metadata: saved=%s current=%s dirty=%t", tab.id, tab.savedEOL, tab.eol, tab.metaDirty)
		}
	}
}

func TestSaveMovesBaselineWhenUndoOccursDuringWrite(t *testing.T) {
	tab := makeEditorTab(1, "file", "old")
	w := setupSplitWorkbench(tab)
	w.splitTab(tab.id)
	peer := w.groupTabs(1)[0]
	tab.st.Buffer.Set("written")
	before := snapshotReload(tab)
	tab.st.Buffer.Undo()

	w.saved(tab, saveResult{before: before, text: "written", written: "written", enc: document.UTF8, eol: document.LF, stamp: document.Stamp{Size: 7}})
	if !tab.dirty() || !peer.dirty() || tab.st.Buffer.String() != "old" {
		t.Fatal("undo during save must preserve the current text and compare it to what was written")
	}
	tab.st.Buffer.Redo()
	if tab.dirty() || peer.dirty() {
		t.Fatal("returning to the text written on disk must be clean in both views")
	}
}

func TestSaveCallbackAfterMoveKeepsEditorChanges(t *testing.T) {
	tab := makeEditorTab(1, "old", "previous")
	w := setupSplitWorkbench(tab)
	tab.st.Buffer.Set("new text")
	tab.saving = true
	before := snapshotReload(tab)
	w.moved("old", "different")
	w.moved("different", "old")
	w.saved(tab, saveResult{before: before, text: "new text", written: "new text", stamp: document.Stamp{Size: 8}})
	if !tab.dirty() || tab.stamp == (document.Stamp{Size: 8}) || tab.saving {
		t.Fatal("stale save result changed the state of a moved tab")
	}
}

func TestFileChangeSerializesWithEditorSave(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "folder")
	tab := makeEditorTab(1, filepath.Join(folder, "document"), "previous")
	w := setupSplitWorkbench(tab)
	tab.saving = true
	if finish := w.beginFileChange([]string{folder}); finish != nil {
		t.Fatal("file change started while a descendant save is in progress")
	}
	tab.saving = false
	finish := w.beginFileChange([]string{folder})
	if finish == nil {
		t.Fatal("file change did not start")
	}
	tab.st.Buffer.Set("new text")
	w.save(tab)
	if tab.saving {
		t.Fatal("a save started while its parent directory was being changed")
	}
	finish()
	if w.tree.changingPath(tab.path) {
		t.Fatal("finished file change kept the path reserved")
	}
}

func TestSaveKeepsBufferWhenDiskChangesBeforeCompletion(t *testing.T) {
	for _, state := range []document.State{document.Deleted, document.Modified} {
		tab := makeEditorTab(1, "file", "previous")
		w := setupSplitWorkbench(tab)
		tab.st.Buffer.Set("saved")
		tab.saving = true
		closed := false
		w.closing = &closeRequest{
			ids: []int{tab.id}, dirty: []int{tab.id}, then: func() { closed = true },
		}
		w.saved(tab, saveResult{
			before: snapshotReload(tab), text: "saved", written: "saved",
			enc: document.UTF8, eol: document.LF, stamp: document.Stamp{Size: 5}, diskState: state,
		})
		if closed || w.confirm == nil || w.canCloseImmediately() || !w.hasTab(tab) {
			t.Fatalf("disk state %v allowed the last copy to close", state)
		}
		if tab.deleted != (state == document.Deleted) || tab.conflict != (state == document.Modified) {
			t.Fatalf("disk state %v was lost: deleted=%v conflict=%v", state, tab.deleted, tab.conflict)
		}
	}
}

func TestLossyDocumentRequiresExplicitReopenBeforeSaving(t *testing.T) {
	tab := makeEditorTab(1, filepath.Join(t.TempDir(), "file"), "disk")
	w := setupSplitWorkbench(tab)
	w.loaded(tab, &document.Doc{Text: "decoded", Lossy: true, Encoding: document.UTF8, EOL: document.LF}, nil, false, nil, true)
	w.splitTab(tab.id)
	peer := w.groupTabs(1)[0]
	peer.st.Buffer.Set("edited")
	w.save(peer)
	w.saveTabWithEncoding(peer, document.Latin1)
	if !peer.lossy || peer.saving || peer.enc != document.UTF8 || w.canAutoSave(peer) {
		t.Fatal("a split view of lossy text allowed overwriting the original")
	}
	if entries := w.statusEncodingMenuEntries(peer); entries[0].Disabled || !entries[1].Disabled {
		t.Fatal("encoding menu did not keep explicit reopen available")
	}
}

func TestSaveVerificationErrorRetainsDraftAndReportsFailure(t *testing.T) {
	tab := makeEditorTab(1, filepath.Join(t.TempDir(), "file"), "old")
	w := setupSplitWorkbench(tab)
	tab.st.Buffer.Set("written")
	before := snapshotReload(tab)
	tab.st.Buffer.Undo()
	tab.saving = true
	w.saved(tab, saveResult{
		before: before, text: "written", written: "written",
		enc: document.UTF8, eol: document.LF, stamp: document.Stamp{Size: 7}, verifyErr: fs.ErrPermission,
	})
	if !tab.conflict || tab.saveErr != fs.ErrPermission || w.canCloseImmediately() {
		t.Fatal("an unreadable post-save destination must keep the in-memory copy protected")
	}
	views := w.draftViews(nil, false)
	if len(views) != 1 || views[0].buffer.String() != "old" {
		t.Fatal("failed disk verification dropped the current draft")
	}
}
