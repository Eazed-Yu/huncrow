package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"

	"github.com/Licoy/huncrow/internal/document"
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

// openFolder prepares the destination before asking to close the old tabs.
func (w *Workbench) openFolder(dir string) {
	if w.openingWorkspace || w.shutDown || w.pendingClose() != nil {
		return
	}
	currentRoot := ""
	if w.ws != nil {
		currentRoot = w.ws.Root()
	}
	w.folderLoad++
	load := w.folderLoad
	w.openingWorkspace = true
	stateDir := w.stateDir()
	fallback := w.fallbackEncoding()
	o := workspace.Options{
		Exclude: slices.Clone(w.set.FilesExclude), Trasher: w.opts.Trasher, Quarantine: w.opts.Quarantine, Watcher: w.opts.Watcher,
	}
	go func() {
		folder, err := loadFolder(dir, currentRoot, stateDir, fallback, o)
		w.update(func() { w.finishFolderLoad(load, folder, err) })
	}()
}

type loadedFolder struct {
	ws       *workspace.Workspace
	same     bool
	drafts   loadedDrafts
	state    session.State
	stateErr error
	trust    gitx.WorkspaceIdentity
	trusted  bool
	trustErr error
}

func loadFolder(dir, currentRoot, stateDir string, fallback document.Encoding, o workspace.Options) (loadedFolder, error) {
	ws, err := workspace.Open(dir, o)
	if err != nil {
		return loadedFolder{}, err
	}
	folder := loadedFolder{ws: ws, same: ws.Root() == currentRoot}
	folder.trust, folder.trusted, folder.trustErr = session.LoadWorkspaceTrust(stateDir, ws.Root())
	if !folder.same && stateDir != "" {
		folder.drafts = openWorkspaceDrafts(stateDir, ws, fallback)
		if folder.drafts.err == nil {
			folder.state, folder.stateErr = session.LoadWorkspace(stateDir, ws)
		}
	}
	return folder, nil
}

// firstOpenUntrusted reports whether folder opens for the first time (it has
// no saved session yet) and is not trusted.
func firstOpenUntrusted(f loadedFolder) bool {
	return !f.same && !f.trusted && f.trustErr == nil && f.stateErr == nil && f.drafts.err == nil &&
		!hasSavedSession(f.state)
}

func (f loadedFolder) close() {
	if f.ws != nil {
		f.ws.Close()
	}
	closeDraftOwner(f.drafts.owner)
}

func (w *Workbench) finishFolderLoad(load uint64, folder loadedFolder, err error) {
	if load != w.folderLoad || w.shutDown {
		folder.close()
		return
	}
	w.openingWorkspace = false
	if err != nil {
		w.toast(locales.OpenFolderFailed(err.Error()))
		return
	}
	if msg := w.draftOpenError(folder.ws.Root(), folder.drafts); msg != "" {
		folder.close()
		w.logf(outputApp, true, msg)
		w.toast(msg)
		return
	}
	if w.pendingClose() != nil {
		folder.close()
		return
	}
	if w.ws != nil && !folder.same {
		w.requestClose(&closeRequest{saveSession: true, then: func() { w.activateFolder(folder) }, cancel: folder.close})
		return
	}
	w.activateFolder(folder)
}

func (w *Workbench) activateFolder(folder loadedFolder) {
	w.wsGen++
	w.closeWorkspace()
	if !folder.same {
		w.closeDrafts()
		w.tree.forgetAll()
		w.nav = navHistory{}
		w.recent = nil
		w.git.msg = ""
		w.search.query = ""
	}
	if folder.stateErr != nil {
		w.logf(outputApp, true, locales.OutputSessionRestoreFailed(folder.stateErr.Error()))
	}
	if folder.trusted && !w.revokedTrust[folder.trust.Workspace.Path] {
		w.allowWorkspace(folder.trust)
	}
	if folder.trustErr != nil {
		w.logf(outputApp, true, locales.WorkspaceTrustFailed(folder.trustErr.Error()))
	}
	w.setWorkspace(folder.ws, w.wsGen, folder.state, folder.same)
	if folder.drafts.owner != nil {
		w.installDrafts(folder.drafts, false)
	}
	if firstOpenUntrusted(folder) && w.trust.ctx == nil && !w.revokedTrust[folder.trust.Workspace.Path] &&
		w.ask == nil && w.saver != nil {
		w.askWorkspaceTrust(folder.trust)
		// Saving the session now marks the folder as seen, so the next open
		// does not ask again however the question is answered.
		w.saver.Update(w.lastSession)
	}
	w.rebuildAppMenu()
	w.noteWorkspaceOpened(folder.ws.Root())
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
