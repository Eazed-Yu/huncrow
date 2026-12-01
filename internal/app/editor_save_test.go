package app

import (
	"testing"

	"github.com/Licoy/huncrow/internal/document"
)

func TestSharedSaveSerializesAndPreservesNewMetadata(t *testing.T) {
	first := makeEditorTab(1, "shared", "text")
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
	tab := makeEditorTab(1, "/folder/document", "previous")
	w := setupSplitWorkbench(tab)
	tab.saving = true
	if finish := w.beginFileChange([]string{"/folder"}); finish != nil {
		t.Fatal("file change started while a descendant save is in progress")
	}
	tab.saving = false
	finish := w.beginFileChange([]string{"/folder"})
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
