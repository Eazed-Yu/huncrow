package app

import (
	"path/filepath"
	"testing"

	"github.com/Licoy/huncrow/internal/document"
)

func TestReloadPreservesNewerEditorState(t *testing.T) {
	for _, tc := range []struct {
		name     string
		change   func(*docTab)
		conflict bool
	}{
		{"text edited", func(tab *docTab) { tab.st.Buffer.Set("new edit") }, true},
		{"metadata edited", func(tab *docTab) { tab.metaVer++ }, true},
		{"tab renamed", func(tab *docTab) { tab.path = "renamed" }, false},
		{"watch moved on", func(tab *docTab) { tab.checkGen++ }, false},
		{"file marked deleted", func(tab *docTab) { tab.deleted = true }, false},
		{"save started", func(tab *docTab) { tab.saving = true }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tab := makeEditorTab(1, "original", "original")
			w := setupSplitWorkbench(tab)
			before := snapshotReload(tab)
			tc.change(tab)
			wantText := tab.st.Buffer.String()
			doc := &document.Doc{Text: "disk", Stamp: document.Stamp{Size: 4}}
			w.finishReload(tab, before, doc, nil, false, nil, true)
			if tab.st.Buffer.String() != wantText || tab.conflict != tc.conflict {
				t.Fatalf("text = %q, conflict = %v; want %q, %v", tab.st.Buffer.String(), tab.conflict, wantText, tc.conflict)
			}
		})
	}
}

func TestOpeningPreviewShowsFileWithoutLoadingFrame(t *testing.T) {
	w := newTestWorkbench(t, "")
	root := attachTestWorkspace(t, w, map[string]string{"a.go": "package a\n", "b.go": "package b\n"})
	first := w.openFile(filepath.Join(root, "a.go"), true)
	if first == nil || first.kind != kindText || first.st.Buffer.String() != "package a\n" {
		t.Fatalf("first preview not shown at once: %+v", first)
	}
	second := w.openFile(filepath.Join(root, "b.go"), true)
	if second != first || len(w.tabs) != 1 {
		t.Fatalf("second file did not reuse the preview tab: %d tabs", len(w.tabs))
	}
	if second.kind != kindText || second.st.Buffer.String() != "package b\n" {
		t.Fatalf("switched preview passed through the loading state: kind=%v", second.kind)
	}
}

func TestOpeningWithoutWaitShowsLoadingState(t *testing.T) {
	w := newTestWorkbench(t, "")
	w.openWait = 0
	root := attachTestWorkspace(t, w, map[string]string{"a.go": "package a\n"})
	if tab := w.openFile(filepath.Join(root, "a.go"), true); tab == nil || tab.kind != kindLoading {
		t.Fatalf("open without a wait budget did not load in the background: %+v", tab)
	}
}
