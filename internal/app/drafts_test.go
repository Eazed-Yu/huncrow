package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/workspace"
)

func TestDraftOwnerBlocksWorkspaceActivation(t *testing.T) {
	dir := t.TempDir()
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	owner, err := session.ClaimDrafts(dir, ws.Root())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeDraftOwner(owner) })
	old, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { old.Close() })
	tab := makeEditorTab(1, filepath.Join(old.Root(), "file"), "original")
	tab.st.Buffer.Set("edit")
	w := setupSplitWorkbench(tab)
	w.ws, w.wsGen, w.sessionReady = old, 3, true
	w.openingWorkspace = true
	folder, err := loadFolder(ws.Root(), old.Root(), dir, "", workspace.Options{})
	if err != nil || !errors.Is(folder.drafts.err, session.ErrDraftsInUse) {
		t.Fatalf("destination was not rejected by the draft lock: %+v, %v", folder.drafts, err)
	}
	w.finishFolderLoad(w.folderLoad, folder, err)
	if w.ws != old || w.wsGen != 3 || !w.sessionReady || w.openingWorkspace ||
		!w.hasTab(tab) || tab.st.Buffer.String() != "edit" || w.pendingClose() != nil || len(w.toasts) != 1 {
		t.Fatal("a locked destination must leave the current workspace and edits active")
	}
}

func TestFolderLoadScopesRecoveryAndReleasesStaleOwner(t *testing.T) {
	dir := t.TempDir()
	root, outside := t.TempDir(), filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Open(root, workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	root = ws.Root()
	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := session.Save(dir, session.State{Root: root, Tabs: []session.Tab{{Path: link}}}); err != nil {
		t.Fatal(err)
	}
	snapshot := session.DraftSnapshot{Sequence: 1, Drafts: []session.Draft{{Path: link, Text: "kept draft"}}}
	if err := session.SaveDrafts(dir, root, snapshot); err != nil {
		t.Fatal(err)
	}
	folder, err := loadFolder(root, "", dir, "", workspace.Options{})
	if err != nil || folder.drafts.err != nil || folder.stateErr != nil {
		t.Fatalf("preflight errors: %v, %v, %v", err, folder.drafts.err, folder.stateErr)
	}
	t.Cleanup(folder.close)
	records := folder.drafts.records
	if len(folder.state.Tabs) != 0 || len(records) != 1 || records[0].doc != nil ||
		!errors.Is(records[0].err, workspace.ErrOutsideWorkspace) || records[0].draft.Text != "kept draft" {
		t.Fatalf("scoped layout and draft recovery: tabs=%+v drafts=%+v", folder.state.Tabs, records)
	}
	w := setupSplitWorkbench()
	w.folderLoad, w.openingWorkspace = 2, true
	w.finishFolderLoad(1, folder, nil)
	if w.ws != nil || !w.openingWorkspace {
		t.Fatal("a stale result must leave the newer load in progress")
	}
	owner, err := session.ClaimDrafts(dir, root)
	if err != nil {
		t.Fatalf("stale load did not release the destination draft lock: %v", err)
	}
	t.Cleanup(func() { closeDraftOwner(owner) })
}

func TestDraftRecoveryWithoutLayoutKeepsMissingAndChangedFiles(t *testing.T) {
	dir := t.TempDir()
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	root := ws.Root()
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
	drafts := openWorkspaceDrafts(dir, ws, "")
	if drafts.err != nil {
		t.Fatal(drafts.err)
	}
	t.Cleanup(func() { closeDraftOwner(drafts.owner) })
	w := setupSplitWorkbench()
	w.ws = ws
	w.installDrafts(drafts, false)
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

	s := &draftState{}
	s.capture(w.draftViews(nil, false))
	if len(s.latest.Drafts) != 1 || s.latest.Drafts[0].Path != old {
		t.Fatal("split buffer must be captured once")
	}
	if err := session.SaveDrafts(dir, root, s.latest); err != nil {
		t.Fatal(err)
	}
	w.moved(old, newPath)
	s.capture(w.draftViews(nil, false))
	if len(s.latest.Drafts) != 1 || s.latest.Drafts[0].Path != newPath || s.latest.Sequence != 2 {
		t.Fatal("rename must replace the old path in one snapshot")
	}

	before := snapshotReload(tab)
	buffer.Set("newer draft")
	w.saved(tab, saveResult{before: before, text: "draft", written: "draft", enc: document.UTF8, eol: document.LF})
	s.capture(w.draftViews(nil, false))
	if len(s.latest.Drafts) != 1 || s.latest.Drafts[0].Text != "newer draft" {
		t.Fatal("saving an older revision must retain the latest draft")
	}
	before = snapshotReload(tab)
	w.saved(tab, saveResult{before: before, text: "newer draft", written: "newer draft", enc: document.UTF8, eol: document.LF})
	s.capture(w.draftViews(nil, false))
	if len(s.latest.Drafts) != 0 || s.latest.Sequence != 4 {
		t.Fatal("successful save must clear the draft with a newer empty snapshot")
	}
}

func TestDiscardClosesOnlyAfterDraftClearCommits(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	tab := makeEditorTab(1, filepath.Join(root, "discard"), "disk")
	tab.st.Buffer.Set("unsaved")
	w := setupSplitWorkbench(tab)
	owner, err := session.ClaimDrafts(dir, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeDraftOwner(owner) })
	s := &draftState{owner: owner}
	w.drafts = s
	s.capture(w.draftViews(nil, false))
	if err := owner.Save(s.latest); err != nil {
		t.Fatal(err)
	}
	s.committed, s.writing = s.latest.Sequence, s.latest.Sequence

	w.closeTabs([]int{tab.id})
	w.discardClose(w.confirm)
	if !w.hasTab(tab) || w.draftClosing == nil || len(s.latest.Drafts) != 0 || s.latest.Sequence != 2 {
		t.Fatal("discard must wait for the higher empty snapshot")
	}
	s.writing = s.latest.Sequence
	if err := owner.Save(s.latest); err != nil {
		t.Fatal(err)
	}
	w.draftsWritten(s, s.latest.Sequence, nil)
	if w.hasTab(tab) || w.draftClosing != nil {
		t.Fatal("successful draft clear should complete the close")
	}
	stored, err := session.LoadDrafts(dir, root)
	if err != nil || stored.Sequence != 2 || len(stored.Drafts) != 0 {
		t.Fatalf("stored snapshot = %+v, %v", stored, err)
	}
}

func TestShutdownFlushesLatestDraftBeforeReleasingOwner(t *testing.T) {
	dir := t.TempDir()
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	root := ws.Root()
	tab := makeEditorTab(1, filepath.Join(root, "file"), "original")
	tab.scope = ws
	w := setupSplitWorkbench(tab)
	w.ws = ws
	drafts := openWorkspaceDrafts(dir, ws, "")
	if drafts.err != nil {
		t.Fatal(drafts.err)
	}
	t.Cleanup(func() { closeDraftOwner(drafts.owner) })
	w.installDrafts(drafts, false)
	tab.st.Buffer.Set("queued draft")
	s := w.drafts
	s.capture(w.draftViews(nil, false))
	s.writing = s.latest.Sequence // The older worker has yet to acquire the store.
	tab.st.Buffer.Set("last edit")
	folder, err := loadFolder(t.TempDir(), root, dir, "", workspace.Options{})
	if err != nil || folder.drafts.err != nil {
		t.Fatalf("prepare destination: %v, %v", err, folder.drafts.err)
	}
	t.Cleanup(folder.close)
	w.finishFolderLoad(w.folderLoad, folder, nil)
	if w.confirm == nil || w.ws != ws {
		t.Fatal("the pending switch must wait for confirmation")
	}
	w.shutdown()

	saved, err := session.LoadDrafts(dir, root)
	if err != nil || saved.Sequence != 2 || len(saved.Drafts) != 1 || saved.Drafts[0].Text != "last edit" {
		t.Fatalf("draft after shutdown = %+v, %v", saved, err)
	}
	if err := session.SaveDrafts(dir, root, session.DraftSnapshot{Sequence: 3}); err != nil {
		t.Fatalf("shutdown did not release draft ownership: %v", err)
	}
	if err := session.SaveDrafts(dir, folder.ws.Root(), session.DraftSnapshot{Sequence: 1}); err != nil {
		t.Fatalf("shutdown did not release the pending destination: %v", err)
	}
}

func TestWorkspaceSessionFlushReportsFailure(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := ws.Close(); err != nil {
			t.Error(err)
		}
	})
	w := setupSplitWorkbench()
	w.ws, w.sessionReady, w.saver = ws, true, session.NewSaver(dir, time.Hour)
	w.flushSession()
	if len(w.toasts) != 1 {
		t.Fatal("a synchronous session write failure must be visible")
	}
}
