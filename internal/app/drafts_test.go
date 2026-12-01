package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/session"
)

func TestDraftRecoveryWithoutLayoutKeepsMissingAndChangedFiles(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	missing := filepath.Join(root, "missing")
	changed := filepath.Join(root, "changed")
	if err := os.WriteFile(changed, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	base, err := document.Stat(changed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(changed, []byte("external"), 0o644); err != nil {
		t.Fatal(err)
	}
	items := []session.Draft{
		{Path: missing, Text: "", Encoding: document.UTF8, EOL: document.LF},
		{Path: changed, Text: "unsaved changes", Stamp: base, Encoding: document.UTF8, EOL: document.CRLF, SavedEOL: document.LF},
	}
	if err := session.SaveDrafts(dir, root, session.DraftSnapshot{Sequence: 7, Drafts: items}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := session.LoadDrafts(dir, root)
	if err != nil {
		t.Fatal(err)
	}
	w := setupSplitWorkbench()
	w.installDrafts(dir, root, snapshot.Sequence, inspectDrafts(snapshot, ""), nil)
	a, b := w.tabForPath(missing), w.tabForPath(changed)
	if a == nil || !a.deleted || !a.dirty() || a.st.Buffer.String() != "" {
		t.Fatal("the empty deleted draft must be restored as recoverable content")
	}
	if b == nil || !b.conflict || !b.dirty() || b.st.Buffer.String() != "unsaved changes" || b.eol != document.CRLF {
		t.Fatal("the divergent file must keep draft text and pending metadata")
	}
	if w.canAutoSave(a) || w.canAutoSave(b) || len(w.drafts.views) != 2 || w.drafts.committed != 7 {
		t.Fatal("restored drafts must be associated with the loaded snapshot until explicit resolution")
	}
}

func TestDraftSnapshotsFollowRenamesAndSaveBaseline(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	old, newPath := filepath.Join(root, "old"), filepath.Join(root, "renamed")
	tab := makeEditorTab(1, old, "original")
	w := setupSplitWorkbench(tab)
	w.splitTab(tab.id)
	buffer := tab.st.Buffer
	buffer.Set("draft")

	s := &draftState{dir: dir, root: root}
	s.capture(w.draftViews(nil))
	if len(s.latest.Drafts) != 1 || s.latest.Drafts[0].Path != old {
		t.Fatal("split buffer must be captured once")
	}
	if err := session.SaveDrafts(dir, root, s.latest); err != nil {
		t.Fatal(err)
	}
	w.moved(old, newPath)
	s.capture(w.draftViews(nil))
	if len(s.latest.Drafts) != 1 || s.latest.Drafts[0].Path != newPath || s.latest.Sequence != 2 {
		t.Fatal("rename must replace the old path in one snapshot")
	}

	before := snapshotReload(tab)
	buffer.Set("newer draft")
	w.saved(tab, saveResult{before: before, text: "draft", written: "draft", enc: document.UTF8, eol: document.LF})
	s.capture(w.draftViews(nil))
	if len(s.latest.Drafts) != 1 || s.latest.Drafts[0].Text != "newer draft" {
		t.Fatal("saving an older revision must retain the latest draft")
	}
	before = snapshotReload(tab)
	w.saved(tab, saveResult{before: before, text: "newer draft", written: "newer draft", enc: document.UTF8, eol: document.LF})
	s.capture(w.draftViews(nil))
	if len(s.latest.Drafts) != 0 || s.latest.Sequence != 4 {
		t.Fatal("successful save must clear the draft with a newer empty snapshot")
	}
}

func TestDiscardClosesOnlyAfterDraftClearCommits(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	tab := makeEditorTab(1, filepath.Join(root, "discard"), "disk")
	tab.st.Buffer.Set("unsaved")
	w := setupSplitWorkbench(tab)
	s := &draftState{dir: dir, root: root}
	w.drafts = s
	s.capture(w.draftViews(nil))
	if err := session.SaveDrafts(dir, root, s.latest); err != nil {
		t.Fatal(err)
	}
	s.committed, s.writing = s.latest.Sequence, s.latest.Sequence

	w.closeTabs([]int{tab.id})
	w.discardClose(w.confirm)
	if !w.hasTab(tab) || s.closing == nil || len(s.latest.Drafts) != 0 || s.latest.Sequence != 2 {
		t.Fatal("discard must wait for the higher empty snapshot")
	}
	s.writing = s.latest.Sequence
	if err := session.SaveDrafts(dir, root, s.latest); err != nil {
		t.Fatal(err)
	}
	w.draftsWritten(s, s.latest.Sequence, nil)
	if w.hasTab(tab) || s.closing != nil {
		t.Fatal("successful draft clear should complete the close")
	}
	stored, err := session.LoadDrafts(dir, root)
	if err != nil || stored.Sequence != 2 || len(stored.Drafts) != 0 {
		t.Fatalf("stored snapshot = %+v, %v", stored, err)
	}
}
