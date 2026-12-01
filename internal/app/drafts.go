package app

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/locales"
)

// draftState belongs to one draft store and is owned by the UI thread.
type draftState struct {
	owner                      *session.DraftOwner
	committed, failed, writing uint64
	views                      []draftView
	latest                     session.DraftSnapshot
}

type draftView struct {
	data    session.Draft
	buffer  *editor.Buffer
	version uint64
}

type draftClose struct {
	*closeRequest
	before []reloadSnapshot
}

func (w *Workbench) draftViews(exclude []int, standalone bool) []draftView {
	var views []draftView
	seenPaths := make(map[string]bool)
	seenBuffers := make(map[*editor.Buffer]bool)
	for _, tab := range w.tabs {
		if (tab.access == standaloneDocument) != standalone || tab.kind != kindText || tab.st == nil || !filepath.IsAbs(tab.path) ||
			slices.Contains(exclude, tab.id) || (!tab.needsClosePrompt() && w.savingTab(tab) == nil) {
			continue
		}
		buffer, path := tab.st.Buffer, filepath.Clean(tab.path)
		if seenPaths[path] || seenBuffers[buffer] {
			continue
		}
		seenPaths[path], seenBuffers[buffer] = true, true
		views = append(views, draftView{
			data: session.Draft{
				Path: path, External: tab.access != workspaceDocument, Encoding: tab.enc, EOL: tab.eol, Stamp: tab.stamp,
				SavedEncoding: tab.savedEnc, SavedEOL: tab.savedEOL,
			},
			buffer: buffer, version: buffer.Version(),
		})
	}
	slices.SortFunc(views, func(a, b draftView) int { return strings.Compare(a.data.Path, b.data.Path) })
	return views
}

// captureDrafts allocates the sequence on the UI thread alongside its contents.
func (s *draftState) capture(views []draftView) {
	if slices.Equal(s.views, views) {
		return
	}
	s.views = views
	items := make([]session.Draft, 0, len(views))
	for _, view := range views {
		item := view.data
		item.Text = view.buffer.String()
		items = append(items, item)
	}
	s.latest = session.DraftSnapshot{Sequence: s.latest.Sequence + 1, Drafts: items}
}

func (w *Workbench) syncDrafts() {
	if w.shutDown {
		return
	}
	closing := w.draftClosing
	if closing != nil && w.draftCloseChanged(closing) {
		w.draftClosing = nil
		w.syncDrafts()
		w.requestClose(closing.closeRequest)
		return
	}
	var exclude []int
	if closing != nil {
		exclude = closing.ids
	}
	ready := true
	for _, s := range w.draftStates() {
		if s != nil {
			s.capture(w.draftViews(exclude, s == w.standaloneDrafts))
			w.writeDrafts(s)
			ready = ready && s.committed == s.latest.Sequence && s.writing == 0
		}
	}
	if ready && closing != nil {
		w.draftClosing = nil
		w.finalizeClose(closing.closeRequest)
	}
}

func (w *Workbench) draftStates() [2]*draftState { return [2]*draftState{w.drafts, w.standaloneDrafts} }

func (w *Workbench) writeDrafts(s *draftState) {
	snapshot := s.latest
	if s.writing != 0 || snapshot.Sequence == s.committed || snapshot.Sequence == s.failed {
		return
	}
	s.writing = snapshot.Sequence
	go func() {
		err := s.owner.Save(snapshot)
		w.update(func() { w.draftsWritten(s, snapshot.Sequence, err) })
	}()
}

// flushDrafts captures the UI's final revision before releasing the owners.
// Each owner serializes its write with any background snapshot already in flight.
func (w *Workbench) flushDrafts() (err error) {
	var exclude []int
	if closing := w.draftClosing; closing != nil && !w.draftCloseChanged(closing) {
		exclude = closing.ids
	}
	for _, s := range w.draftStates() {
		if s != nil {
			s.capture(w.draftViews(exclude, s == w.standaloneDrafts))
			if s.latest.Sequence != s.committed {
				err = errors.Join(err, s.owner.Flush(s.latest))
			}
		}
	}
	return err
}

func (w *Workbench) draftsWritten(s *draftState, sequence uint64, err error) {
	if (w.drafts != s && w.standaloneDrafts != s) || w.shutDown || s.writing != sequence {
		return
	}
	s.writing = 0
	if err != nil {
		s.failed = sequence
		msg := locales.DraftWriteFailed(err.Error())
		w.logf(outputApp, true, msg)
		w.toast(msg)
		if w.draftClosing != nil {
			w.draftClosing.cancelClose()
			w.draftClosing = nil
		}
	} else {
		s.committed = sequence
	}
	w.syncDrafts()
}

func (w *Workbench) closeAfterDrafts(req *closeRequest) {
	before := make([]reloadSnapshot, len(req.ids))
	for i, id := range req.ids {
		if tab := w.tab(id); tab != nil {
			before[i] = snapshotReload(tab)
		}
	}
	w.draftClosing = &draftClose{closeRequest: req, before: before}
	// Retrying an explicit close may retry the same snapshot after a write error.
	for _, s := range w.draftStates() {
		if s != nil {
			s.failed = 0
		}
	}
	w.syncDrafts()
}

func (w *Workbench) draftCloseChanged(req *draftClose) bool {
	if req.saveSession && !slices.Equal(req.ids, w.tabIDs()) {
		return true
	}
	if w.closeBlockedByIO(req.ids) {
		return true
	}
	for i, id := range req.ids {
		if t := w.tab(id); t != nil {
			old, now := req.before[i], snapshotReload(t)
			if !sameAutoSaveRevision(old, now) || old.deleted != now.deleted ||
				old.conflict != now.conflict || old.force != now.force {
				return true
			}
		}
	}
	return false
}

func (w *Workbench) draftsNeedClose() bool {
	for _, s := range w.draftStates() {
		if s != nil && (s.writing != 0 || len(s.views) != 0 || s.latest.Sequence != s.committed) {
			return true
		}
	}
	return false
}
