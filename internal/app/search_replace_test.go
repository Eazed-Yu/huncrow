package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/search"
	"github.com/Licoy/huncrow/internal/workspace"
)

func TestSearchReplacementRequiresCompletedCurrentQuery(t *testing.T) {
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	w := setupSplitWorkbench()
	w.ws, w.wsCtx = ws, t.Context()
	w.search.query = "before"
	w.search.files = []*searchFile{{}}
	w.search.resultQuery = w.searchQuery()
	if w.canReplaceSearchResults() {
		t.Fatal("unfinished results were replaceable")
	}
	w.search.completed = true
	if !w.canReplaceSearchResults() {
		t.Fatal("completed result was disabled")
	}
	w.search.replace = "after"
	if !w.canReplaceSearchResults() {
		t.Fatal("changing replacement text invalidated existing results")
	}
	w.search.caseSens = true
	if w.canReplaceSearchResults() {
		t.Fatal("old case filter allowed replacement")
	}
	w.search.caseSens = false
	w.set.SearchExclude = []string{"*.txt"}
	if w.canReplaceSearchResults() {
		t.Fatal("old settings allowed replacement")
	}
	w.search.resultQuery = w.searchQuery()
	ctx, cancel := context.WithCancel(t.Context())
	w.search.replacing, w.search.replaceCancel = true, cancel
	gen := w.search.replaceGen
	w.dropResults()
	if !errors.Is(ctx.Err(), context.Canceled) || w.search.replacing ||
		w.search.replaceGen == gen || w.canReplaceSearchResults() {
		t.Fatal("workspace reset did not cancel and invalidate replacement")
	}
}

func TestSearchReplacementChecksEditorSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	tab := makeEditorTab(1, path, "old")
	w := setupSplitWorkbench(tab)
	tab.st.Buffer.Set("find again")
	q := search.Query{Pattern: "find", Overlay: map[string]string{path: "find"}}
	result := search.FileResult{Path: path}
	var sum search.ReplaceSummary
	if !w.replaceInOpenFile(q, "done", result, &sum) || tab.st.Buffer.String() != "find again" {
		t.Fatal("stale search changed the editor buffer")
	}
	if len(sum.Skipped) != 1 || !errors.Is(sum.Skipped[0].Reason, document.ErrConflict) {
		t.Fatalf("stale buffer was not reported: %+v", sum)
	}
	q.Overlay[path] = "find again"
	q.Regex = false
	if !w.replaceInOpenFile(q, "done", result, &sum) || tab.st.Buffer.String() != "done again" {
		t.Fatal("matching buffer snapshot was not replaced")
	}
	sum.Skipped = append(sum.Skipped, search.Skipped{Reason: document.ErrReadOnly})
	if changed, failed := replacementCounts(sum); changed != 1 || failed != 1 || sum.Replacements != 1 {
		t.Fatalf("failed to retain both outcomes: changed=%d failed=%d sum=%+v", changed, failed, sum)
	}
}
