package app

import (
	"testing"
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
