package app

import (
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
