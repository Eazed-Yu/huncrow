package app

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/locales"
)

func (w *Workbench) openStandaloneFile(path string, preview bool) *docTab {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !utf8.ValidString(path) || strings.ContainsRune(path, 0) {
		w.toast(locales.OpenDocumentFailed(fs.ErrInvalid.Error()))
		return nil
	}
	if !w.ensureStandaloneDrafts(func() { w.openStandaloneFile(path, preview) }) {
		return nil
	}
	return w.openDocument(path, preview, w.activeGroup, standaloneDocument)
}

// ensureStandaloneDrafts queues an open until recovery and ownership are ready.
func (w *Workbench) ensureStandaloneDrafts(open func()) bool {
	if w.shutDown {
		return false
	}
	if w.standaloneDrafts != nil || w.stateDir() == "" {
		return true
	}
	w.standalonePending = append(w.standalonePending, open)
	if w.standaloneLoad == nil {
		w.loadStandaloneDrafts(false)
	}
	return false
}

func openStandaloneDrafts(dir string, fallback document.Encoding, recoverOnly bool) loadedDrafts {
	owner, err := session.ClaimStandaloneDrafts(dir, recoverOnly)
	drafts := readDraftOwner(owner, err, nil, fallback)
	if recoverOnly && drafts.err == nil && len(drafts.records) == 0 {
		closeDraftOwner(drafts.owner)
		return loadedDrafts{}
	}
	return drafts
}

// Startup only takes ownership if there is a draft to restore. An explicit
// open waits for ownership before presenting an editable standalone tab.
func (w *Workbench) loadStandaloneDrafts(recoverOnly bool) {
	dir := w.stateDir()
	if dir == "" {
		w.startWorkspace()
		return
	}
	// Only the UI or shutdown consumes the result. The worker can publish it
	// even when the window can no longer run the queued update.
	load := make(chan loadedDrafts, 1)
	w.standaloneLoad = load
	fallback := w.fallbackEncoding()
	go func() {
		load <- openStandaloneDrafts(dir, fallback, recoverOnly)
		w.update(func() {
			if w.standaloneLoad == load {
				w.finishStandaloneDraftLoad(<-load, recoverOnly)
			}
		})
	}()
}

func (w *Workbench) finishStandaloneDraftLoad(drafts loadedDrafts, recoverOnly bool) {
	w.standaloneLoad = nil
	if drafts.err != nil {
		closeDraftOwner(drafts.owner)
		msg := locales.DraftRestoreFailed(drafts.err.Error())
		if errors.Is(drafts.err, session.ErrDraftsInUse) {
			msg = locales.StandaloneDraftsInUse()
		}
		w.logf(outputApp, true, msg)
		w.toast(msg)
		w.standalonePending = nil
	} else if drafts.owner != nil {
		w.installDrafts(drafts, true)
		pending := w.standalonePending
		w.standalonePending = nil
		for _, open := range pending {
			open()
		}
	} else if len(w.standalonePending) != 0 {
		w.loadStandaloneDrafts(false)
	}
	if recoverOnly {
		w.startWorkspace()
	}
}

func (w *Workbench) closeStandaloneDrafts() {
	if load := w.standaloneLoad; load != nil {
		w.standaloneLoad = nil
		closeDraftOwner((<-load).owner)
	}
	w.standalonePending = nil
	if w.standaloneDrafts != nil {
		closeDraftOwner(w.standaloneDrafts.owner)
		w.standaloneDrafts = nil
	}
}

func (w *Workbench) startWorkspace() {
	if w.opts.Open == "" {
		w.loadRecent(true)
	} else if w.folderLoad == 0 {
		w.openFolder(w.opts.Open)
	}
}
