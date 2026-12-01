package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"

	"github.com/Licoy/huncrow/internal/fsutil"
	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/workspace"
	"github.com/Licoy/huncrow/locales"
)

// chooseFolder asks the user for a folder with the system's dialog, and
// opens it.
func (w *Workbench) chooseFolder() {
	if w.opening || w.win == nil {
		return
	}
	w.opening = true
	win := w.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: win, Title: locales.OpenFolderTitle(), ButtonLabel: locales.ActionOpen(),
			Directory: true, CreateDirectories: true,
		})
		w.update(func() {
			w.opening = false
			if err != nil || len(paths) == 0 {
				return
			}
			w.openFolder(paths[0])
		})
	}()
}

// openFolder opens dir as the workspace, in place of the one open. Tabs
// of another folder close first, asking about their unsaved changes while
// persisting the outgoing workspace's session beforehand.
func (w *Workbench) openFolder(dir string) {
	same := w.ws != nil && fsutil.EqualPath(w.ws.Root(), dir)
	if w.ws != nil && !same && (len(w.tabs) > 0 || w.draftsNeedClose()) {
		w.askCloseWithSave(w.tabIDs(), true, func() { w.openFolder(dir) })
		return
	}
	if w.ws != nil && !same {
		w.flushSession()
		w.sessionReady = false
	}
	w.closeWorkspace()
	if !same {
		w.drafts = nil
		w.tree.forgetAll()
		w.nav = navHistory{}
		w.recent = nil
		w.git.msg = ""
		w.search.query = ""
	}
	w.wsGen++
	gen := w.wsGen
	stateDir := w.stateDir()
	fallback := w.fallbackEncoding()
	o := workspace.Options{
		Exclude: slices.Clone(w.set.FilesExclude), Trasher: w.opts.Trasher, Quarantine: w.opts.Quarantine, Watcher: w.opts.Watcher,
	}
	go func() {
		ws, err := workspace.Open(dir, o)
		var st session.State
		var id gitx.WorkspaceIdentity
		var trusted bool
		var trustErr error
		var stErr, draftErr error
		var snapshot session.DraftSnapshot
		var recovered []recoveredDraft
		var recent []session.RecentEntry
		if err == nil {
			id, trusted, trustErr = session.LoadWorkspaceTrust(stateDir, ws.Root())
		}
		if err == nil && stateDir != "" {
			if !same {
				st, stErr = session.LoadWorkspace(stateDir, ws)
				snapshot, draftErr = session.LoadDrafts(stateDir, ws.Root())
				if draftErr == nil {
					recovered = inspectWorkspaceDrafts(snapshot, fallback, ws)
				}
			}
			_ = session.AddRecent(stateDir, ws.Root())
			recent = session.Recent(stateDir)
		}
		w.update(func() {
			if gen != w.wsGen {
				if ws != nil {
					ws.Close()
				}
				return
			}
			if err != nil {
				w.toast(locales.OpenFolderFailed(err.Error()))
				return
			}
			if stateDir != "" {
				w.recentFolders = recent
			}
			if stErr != nil {
				w.logf(outputApp, true, locales.OutputSessionRestoreFailed(stErr.Error()))
			}
			if trusted && !w.revokedTrust[id.Workspace.Path] {
				w.allowWorkspace(id)
			}
			if trustErr != nil {
				w.logf(outputApp, true, locales.WorkspaceTrustFailed(trustErr.Error()))
			}
			w.setWorkspace(ws, gen, st, same)
			if !same && stateDir != "" {
				w.installDrafts(stateDir, ws.Root(), snapshot.Sequence, recovered, draftErr)
			}
			w.rebuildAppMenu()
		})
	}()
}

// setWorkspace makes ws the workspace: restores its session state, lists its
// folder, and watches for changes on disk.
func (w *Workbench) setWorkspace(ws *workspace.Workspace, gen uint64, st session.State, same bool) {
	w.ws = ws
	w.wsCtx, w.wsCancel = context.WithCancel(context.Background())
	w.degraded = false
	w.tree.reset()
	if !same {
		w.restoreSession(st)
		w.logf(outputApp, false, locales.OutputWorkspaceOpened(ws.Root()))
	}
	w.sessionReady = true
	w.lastSession = w.sessionState()
	w.startIndex()
	w.detectGit()
	if ws.Root() != "" {
		w.listDir(ws.Root())
		for dir := range w.tree.state.Open.All() {
			w.listDir(dir)
		}
	}
	if w.opts.Watcher == nil {
		return
	}
	ctx, stop := context.WithCancel(w.wsCtx)
	w.wsStop = stop
	err := ws.Watch(ctx, func(changes []workspace.Change) {
		w.update(func() {
			if gen == w.wsGen {
				w.applyChanges(changes)
			}
		})
	})
	if err != nil {
		stop()
		w.wsStop = nil
	}
}

// closeWorkspace stops the workspace open, if any.
func (w *Workbench) closeWorkspace() {
	w.recoveryDialog = nil
	if w.wsCancel != nil {
		w.wsCancel()
		w.wsCtx, w.wsCancel = nil, nil
	}
	w.stopWorkspaceTrust()
	w.stopLSP()
	w.stopIndex()
	w.dropResults()
	w.closeRepo()
	w.git.failure, w.git.failMsg = gitOK, ""
	if w.wsStop != nil {
		w.wsStop()
		w.wsStop = nil
	}
	if ws := w.ws; ws != nil {
		w.ws = nil
		go ws.Close()
	}
}

// projectName is the name of the folder open, "" for none.
func (w *Workbench) projectName() string {
	if w.ws == nil {
		return ""
	}
	return filepath.Base(w.ws.Root())
}

// relPath returns path relative to the folder open, with slashes, or path
// itself outside it.
func (w *Workbench) relPath(path string) string {
	if w.ws == nil {
		return path
	}
	rel, err := filepath.Rel(w.ws.Root(), path)
	if err != nil || rel == ".." || len(rel) > 2 && rel[:3] == ".."+string(filepath.Separator) {
		return path
	}
	return filepath.ToSlash(rel)
}

// applyChanges follows changes on disk: the folders of the tree they are
// in list again, and the tabs of files changed check them.
func (w *Workbench) applyChanges(changes []workspace.Change) {
	w.indexChanges(changes)
	w.gitWorkspaceChanged(changes)
	dirs := map[string]bool{}
	files := map[string]bool{}
	for _, ch := range changes {
		switch ch.Op {
		case workspace.Degraded:
			if !w.degraded {
				w.degraded = true
				w.toast(locales.WatchDegraded())
			}
			continue
		case workspace.Hint:
			dirs[ch.Path] = true
			for _, t := range w.tabs {
				if inside(t.path, ch.Path) {
					files[t.path] = true
				}
			}
			continue
		}
		for _, p := range []string{ch.Path, ch.OldPath} {
			if p == "" {
				continue
			}
			dirs[filepath.Dir(p)] = true
			if ch.Op == workspace.Removed || ch.Op == workspace.Renamed {
				w.tree.forget(p)
			}
			for _, t := range w.tabs {
				if inside(t.path, p) {
					files[t.path] = true
				}
			}
		}
	}
	for dir := range dirs {
		if w.tree.loaded(dir) {
			w.listDir(dir)
		}
	}
	for _, t := range w.tabs {
		if files[t.path] {
			w.check(t)
		}
	}
}

// opError is the message of an error of a file operation.
func opError(err error) string {
	switch {
	case errors.Is(err, workspace.ErrExists):
		return locales.ErrorExists()
	case errors.Is(err, workspace.ErrOutsideWorkspace):
		return locales.ErrorOutsideWorkspace()
	case errors.Is(err, workspace.ErrIntoSelf):
		return locales.ErrorIntoSelf()
	}
	return err.Error()
}
