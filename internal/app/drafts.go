package app

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/locales"
)

// draftState belongs to one workspace and is owned by the UI thread.
type draftState struct {
	owner                      *session.DraftOwner
	committed, failed, writing uint64
	views                      []draftView
	latest                     session.DraftSnapshot
	closing                    *draftClose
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

func (w *Workbench) draftViews(exclude []int) []draftView {
	var views []draftView
	seenPaths := make(map[string]bool)
	seenBuffers := make(map[*editor.Buffer]bool)
	for _, tab := range w.tabs {
		if tab.kind != kindText || tab.st == nil || !filepath.IsAbs(tab.path) ||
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
				Path: path, External: tab.external, Encoding: tab.enc, EOL: tab.eol, Stamp: tab.stamp,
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
	s := w.drafts
	if s == nil || w.shutDown {
		return
	}
	close := s.closing
	if close != nil && w.draftCloseChanged(close) {
		s.closing = nil
		s.capture(w.draftViews(nil))
		w.writeDrafts(s)
		w.requestClose(close.closeRequest)
		return
	}
	var exclude []int
	if close != nil {
		exclude = close.ids
	}
	s.capture(w.draftViews(exclude))
	if s.committed == s.latest.Sequence && s.writing == 0 && close != nil {
		s.closing = nil
		w.finalizeClose(close.closeRequest)
		return
	}
	w.writeDrafts(s)
}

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

// flushDrafts captures the UI's final revision before releasing the owner.
// The owner serializes this write with any background snapshot already in flight.
func (w *Workbench) flushDrafts() error {
	s := w.drafts
	if s == nil {
		return nil
	}
	var exclude []int
	if close := s.closing; close != nil && !w.draftCloseChanged(close) {
		exclude = close.ids
	}
	s.capture(w.draftViews(exclude))
	if s.latest.Sequence == s.committed {
		return nil
	}
	return s.owner.Flush(s.latest)
}

func (w *Workbench) draftsWritten(s *draftState, sequence uint64, err error) {
	if w.drafts != s || w.shutDown || s.writing != sequence {
		return
	}
	s.writing = 0
	if err != nil {
		s.failed = sequence
		msg := locales.DraftWriteFailed(err.Error())
		w.logf(outputApp, true, msg)
		w.toast(msg)
		if s.closing != nil {
			s.closing.cancelClose()
		}
		s.closing = nil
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
	w.drafts.closing = &draftClose{closeRequest: req, before: before}
	// Retrying an explicit close may retry the same snapshot after a write error.
	w.drafts.failed = 0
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
	s := w.drafts
	return s != nil && (s.writing != 0 || len(s.views) != 0 || s.latest.Sequence != s.committed)
}
