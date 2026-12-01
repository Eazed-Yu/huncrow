package app

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/fsutil"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/workspace"
	"github.com/Licoy/huncrow/locales"
)

type recoveredDraft struct {
	draft session.Draft
	doc   *document.Doc
	state document.State
	err   error
}

func inspectDrafts(snapshot session.DraftSnapshot, fallback document.Encoding) []recoveredDraft {
	return inspectWorkspaceDrafts(snapshot, fallback, nil)
}

func inspectWorkspaceDrafts(snapshot session.DraftSnapshot, fallback document.Encoding, ws *workspace.Workspace) []recoveredDraft {
	records := make([]recoveredDraft, 0, len(snapshot.Drafts))
	for _, draft := range snapshot.Drafts {
		record := recoveredDraft{draft: draft}
		file := document.File{Path: draft.Path}
		if !draft.External {
			file.Workspace = ws
		}
		doc, err := file.Load(document.LoadOptions{
			Encoding: draft.SavedEncoding, Fallback: fallback,
		})
		switch {
		case errors.Is(err, fs.ErrNotExist):
			record.state = document.Deleted
		case err != nil:
			record.state, record.err = document.Modified, err
		default:
			record.doc = &document.Doc{Stamp: doc.Stamp, Indent: doc.Indent, ReadOnly: doc.ReadOnly, Lossy: doc.Lossy}
			target := draft.Stamp.WorkspaceTarget
			if target == "" && file.Workspace != nil {
				target, _ = filepath.Rel(file.Workspace.Root(), draft.Path)
			}
			if draft.Stamp == (document.Stamp{}) || doc.Stamp.WorkspaceTarget != target || doc.Stamp.Size != draft.Stamp.Size ||
				doc.Stamp.Sum != draft.Stamp.Sum || doc.Kind != document.Text {
				record.state = document.Modified
			}
		}
		records = append(records, record)
	}
	return records
}

func (w *Workbench) installDrafts(dir, root string, sequence uint64, records []recoveredDraft, err error) {
	if err != nil {
		msg := locales.DraftRestoreFailed(err.Error())
		w.logf(outputApp, true, msg)
		w.toast(msg)
		return
	}
	for _, record := range records {
		if tab := w.tabForPath(record.draft.Path); tab != nil && tab.needsClosePrompt() {
			msg := locales.DraftOpenConflict(tab.name())
			w.logf(outputApp, true, msg)
			w.toast(msg)
			return
		}
	}
	s := &draftState{dir: dir, root: root, committed: sequence, latest: session.DraftSnapshot{Sequence: sequence}}
	w.drafts = s
	restored := make(map[string]bool, len(records))
	for _, record := range records {
		w.installDraft(record)
		restored[record.draft.Path] = true
	}
	for _, view := range w.draftViews(nil) {
		if restored[view.data.Path] {
			s.views = append(s.views, view)
		}
	}
}

func (w *Workbench) installDraft(record recoveredDraft) {
	d := record.draft
	var views []*docTab
	for _, t := range w.tabs {
		if t.path != "" && t.external == d.External && fsutil.EqualPath(t.path, d.Path) {
			views = append(views, t)
		}
	}
	if len(views) == 0 {
		t := &docTab{id: w.nextID, group: w.activeGroup, path: d.Path, external: d.External}
		if !d.External {
			t.scope = w.ws
		}
		w.nextID++
		w.tabs = append(w.tabs, t)
		views = append(views, t)
	}
	tab := views[0]
	for _, view := range views {
		if view.st != nil {
			tab = view
			break
		}
	}
	doc := document.Doc{Text: d.Text, Encoding: d.SavedEncoding, EOL: d.SavedEOL, Stamp: d.Stamp}
	if record.doc != nil {
		doc.Indent, doc.ReadOnly, doc.Lossy = record.doc.Indent, record.doc.ReadOnly, record.doc.Lossy
		if record.state == document.Unchanged {
			doc.Stamp = record.doc.Stamp
		}
	}
	w.gen++
	tab.loadGen = w.gen
	tab.path = d.Path
	w.loaded(tab, &doc, nil, longestLine(d.Text) > longLineSize, nil, tab.st != nil)
	tab.enc, tab.eol = d.Encoding, d.EOL
	tab.updateMetaDirty()
	tab.preview, tab.recovered = false, true
	tab.deleted, tab.conflict = record.state == document.Deleted, record.state == document.Modified
	tab.err = record.err
	for _, view := range views {
		if view != tab {
			w.populatePeerTab(view, tab)
			view.preview = false
			if view.goTo != nil {
				view.st.GoTo(*view.goTo)
				view.goTo = nil
			}
		}
	}
	if w.activeTab() == nil {
		w.activate(tab.id, false)
	}
}
