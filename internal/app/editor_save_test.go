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
	version, metaVersion := first.st.Buffer.Version(), first.metaVer
	w.setTabEOL(peer, document.CRLF)
	w.save(peer)
	if peer.saving {
		t.Fatal("the second view started another save for the same buffer")
	}
	if first.eol != document.CRLF || !first.metaDirty || !peer.metaDirty {
		t.Fatal("editing metadata in one view must update the shared document")
	}

	w.saved(first, first.path, "text", "text", version, metaVersion, document.UTF8, document.LF, document.Stamp{Size: 4}, nil)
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
	version := tab.st.Buffer.Version()
	tab.st.Buffer.Undo()

	w.saved(tab, tab.path, "written", "written", version, tab.metaVer, document.UTF8, document.LF, document.Stamp{Size: 7}, nil)
	if !tab.dirty() || !peer.dirty() || tab.st.Buffer.String() != "old" {
		t.Fatal("undo during save must preserve the current text and compare it to what was written")
	}
	tab.st.Buffer.Redo()
	if tab.dirty() || peer.dirty() {
		t.Fatal("returning to the text written on disk must be clean in both views")
	}
}
