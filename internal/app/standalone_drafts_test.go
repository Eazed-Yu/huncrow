package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/workspace"
)

func TestShutdownReleasesUndeliveredStandaloneDraftOwner(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		w := New(Options{StateDir: dir})
		t.Cleanup(w.shutdown)
		w.loadStandaloneDrafts(false)
		// The worker claims the lock, but there is no window to deliver its update.
		synctest.Wait()
		owner, err := session.ClaimStandaloneDrafts(dir, false)
		closeDraftOwner(owner)
		if !errors.Is(err, session.ErrDraftsInUse) {
			t.Fatalf("standalone loader did not hold the lock: %v", err)
		}

		w.shutdown()
		owner, err = session.ClaimStandaloneDrafts(dir, false)
		closeDraftOwner(owner)
		if err != nil {
			t.Fatalf("shutdown did not release the standalone draft lock: %v", err)
		}
	})
}

func TestStandaloneDraftsRecoverAlongsideWorkspace(t *testing.T) {
	dir := t.TempDir()
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	root := ws.Root()
	ws.Close()
	settingsFile := filepath.Join(root, "settings.json")
	themeFile := filepath.Join(root, "theme.json")
	w := New(Options{StateDir: dir})
	t.Cleanup(w.shutdown)
	w.loadStandaloneDrafts(false)
	for _, path := range []string{settingsFile, themeFile} {
		if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
		if tab := w.openExternalFile(path, false); tab != nil {
			t.Fatal("the editor must wait for standalone draft ownership")
		}
	}
	w.finishStandaloneDraftLoad(<-w.standaloneLoad, false)
	for _, path := range []string{settingsFile, themeFile} {
		tab := w.scopedTab(path, -1, standaloneDocument)
		if tab == nil || tab.scope != nil {
			t.Fatalf("standalone explicit open did not resume: %s", path)
		}
		doc, err := tab.documentFile().Load(document.LoadOptions{})
		if err != nil {
			t.Fatal(err)
		}
		w.loaded(tab, doc, nil, false, nil, false)
		tab.st.Buffer.Set("standalone edit")
	}
	tab := w.activeTab()
	w.splitTab(tab.id)
	if err := w.flushDrafts(); err != nil {
		t.Fatal(err)
	}
	w.activeTab().st.Buffer.Set("last edit")
	w.shutdown()

	if err := os.WriteFile(settingsFile, []byte("changed original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(themeFile); err != nil {
		t.Fatal(err)
	}
	wsDraft := session.Draft{Path: settingsFile, Text: "workspace edit", External: true}
	if err := session.SaveDrafts(dir, root, session.DraftSnapshot{Sequence: 1, Drafts: []session.Draft{wsDraft}}); err != nil {
		t.Fatal(err)
	}
	restored := New(Options{StateDir: dir})
	t.Cleanup(restored.shutdown)
	restored.loadStandaloneDrafts(true)
	restored.finishStandaloneDraftLoad(<-restored.standaloneLoad, true)
	if restored.standaloneDrafts == nil || len(restored.standaloneDrafts.latest.Drafts) != 2 {
		t.Fatal("split views must be captured once and both drafts restored at startup")
	}
	assertStandaloneWorkspaceActivation(t, restored, [2]string{settingsFile, themeFile})
}

func assertStandaloneWorkspaceActivation(t *testing.T, w *Workbench, paths [2]string) {
	t.Helper()
	settingsFile, themeFile := paths[0], paths[1]
	folder, err := loadFolder(filepath.Dir(settingsFile), "", w.stateDir(), "", workspace.Options{})
	if err != nil || folder.drafts.err != nil {
		t.Fatalf("folder preflight: %v, %v", err, folder.drafts.err)
	}
	w.finishFolderLoad(w.folderLoad, folder, nil)
	settings := w.scopedTab(settingsFile, -1, standaloneDocument)
	theme := w.scopedTab(themeFile, -1, standaloneDocument)
	wsTab := w.scopedTab(settingsFile, -1, externalDocument)
	if w.ws != folder.ws || settings == nil || theme == nil || wsTab == nil {
		t.Fatal("workspace activation must preserve both standalone drafts")
	}
	if !settings.conflict || !settings.dirty() || settings.st.Buffer.String() != "standalone edit" ||
		!theme.deleted || !theme.dirty() || theme.st.Buffer.String() != "last edit" || w.canAutoSave(settings) || w.canAutoSave(theme) {
		t.Fatal("independently changed and deleted files must keep their recovery buffers and block autosave")
	}
	if wsTab.st.Buffer == settings.st.Buffer || wsTab.st.Buffer.String() != "workspace edit" || len(w.sessionState().Tabs) != 1 {
		t.Fatal("standalone buffers must stay separate from workspace draft data and layout")
	}
	if content, err := os.ReadFile(settingsFile); err != nil || string(content) != "changed original" {
		t.Fatalf("recovery changed the original: %q, %v", content, err)
	}
	if _, err := os.Stat(themeFile); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("recovery recreated a deleted original: %v", err)
	}
}

func TestStandaloneDraftContentionKeepsCurrentEdits(t *testing.T) {
	dir := t.TempDir()
	tab := makeEditorTab(1, filepath.Join(t.TempDir(), "existing"), "disk")
	tab.st.Buffer.Set("kept edit")
	w := setupSplitWorkbench(tab)
	w.opts.StateDir = dir
	pending := filepath.Join(t.TempDir(), "selected")
	owner, err := session.ClaimStandaloneDrafts(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeDraftOwner(owner) })
	t.Cleanup(w.shutdown)
	w.openExternalFile(pending, false)
	w.finishStandaloneDraftLoad(<-w.standaloneLoad, false)
	if w.standaloneDrafts != nil || w.standaloneLoad != nil || len(w.standalonePending) != 0 || len(w.toasts) != 0 ||
		len(w.tabs) != 2 || w.activeTab().path != pending || tab.st.Buffer.String() != "kept edit" {
		t.Fatal("a busy draft lock must allow opening a file silently and preserve open edits")
	}
	closeDraftOwner(owner)
	if !w.hasTab(tab) || tab.st.Buffer.String() != "kept edit" {
		t.Fatal("closing the owner must preserve edits in the other window")
	}
}

func TestStandaloneDraftsKeepBufferOnFailedSwitch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "loose.txt")
	tab := makeEditorTab(1, path, "disk")
	tab.access = standaloneDocument
	tab.st.Buffer.Set("loose draft")
	w := setupSplitWorkbench(tab)
	t.Cleanup(w.shutdown)
	w.installDrafts(openStandaloneDrafts(dir, "", false), true)
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	owner, err := session.ClaimDrafts(dir, ws.Root())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeDraftOwner(owner) })
	folder, err := loadFolder(ws.Root(), "", dir, "", workspace.Options{})
	if err != nil || !errors.Is(folder.drafts.err, session.ErrDraftsInUse) {
		t.Fatalf("expected locked folder: %v, %v", err, folder.drafts.err)
	}
	w.finishFolderLoad(w.folderLoad, folder, nil)
	if w.ws != nil || !w.hasTab(tab) || !tab.dirty() || w.pendingClose() != nil || w.standaloneDrafts == nil {
		t.Fatal("destination failure must leave the standalone tab and its owner in place")
	}
	w.shutdown()
	restored := openStandaloneDrafts(dir, "", true)
	t.Cleanup(func() { closeDraftOwner(restored.owner) })
	if restored.err != nil || len(restored.records) != 1 || restored.records[0].draft.Text != "loose draft" {
		t.Fatalf("latest standalone content not flushed after the failed switch: %+v", restored)
	}
}

func TestDiscardWaitsForBothDraftStores(t *testing.T) {
	dir := t.TempDir()
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	workspaceTab := makeEditorTab(1, filepath.Join(ws.Root(), "workspace"), "disk")
	loose := makeEditorTab(2, filepath.Join(t.TempDir(), "loose"), "disk")
	loose.access = standaloneDocument
	w := setupSplitWorkbench(workspaceTab, loose)
	w.ws = ws
	t.Cleanup(w.shutdown)
	w.installDrafts(openWorkspaceDrafts(dir, ws, ""), false)
	w.installDrafts(openStandaloneDrafts(dir, "", false), true)
	states := w.draftStates()
	for i, s := range states {
		w.tabs[i].st.Buffer.Set("draft")
		s.capture(w.draftViews(nil, s == w.standaloneDrafts))
		if err := s.owner.Save(s.latest); err != nil {
			t.Fatal(err)
		}
		s.committed, s.writing = s.latest.Sequence, s.latest.Sequence
	}
	w.closeTabs(w.tabIDs())
	w.discardClose(w.confirm)
	for _, s := range states {
		if len(s.latest.Drafts) != 0 || s.latest.Sequence != 2 {
			t.Fatal("discard must stage a higher empty snapshot in both stores")
		}
		s.writing = s.latest.Sequence
	}
	for i, s := range states {
		if len(w.tabs) != 2 || w.pendingClose() == nil {
			t.Fatal("neither tab may close until both stores acknowledge discard")
		}
		if err := s.owner.Save(s.latest); err != nil {
			t.Fatal(err)
		}
		w.draftsWritten(s, s.latest.Sequence, nil)
		if i == 1 && (len(w.tabs) != 0 || w.pendingClose() != nil) {
			t.Fatal("both acknowledged drops must finish closing the tabs")
		}
	}
}
