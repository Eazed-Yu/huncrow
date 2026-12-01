package app

import (
	"slices"

	"github.com/egoist/mygo"
)

type quitApproval struct {
	valid  func() bool
	commit func()
}

type quitPlan struct {
	approvals   map[*appWindow]quitApproval
	waiting     *appWindow
	approvedAll bool
}

func (a *App) requestQuit() { a.quit() }

func (a *App) beforeQuit(e *mygo.QuitEvent) {
	if e.SessionEnding {
		a.quitting = nil
		for _, w := range a.windows {
			w.wb.shutdown()
		}
		return
	}
	if plan := a.quitting; plan != nil {
		if !plan.approvedAll {
			e.PreventDefault()
			return
		}
		// The user could edit or open a window while the second native quit
		// was queued. Recheck all approvals before dropping any tabs.
		if next := a.nextQuitWindow(plan); next != nil {
			e.PreventDefault()
			plan.approvedAll = false
			a.askQuitWindow(plan, next)
			return
		}
		for _, w := range a.windows {
			if approval, ok := plan.approvals[w]; ok {
				approval.commit()
			}
		}
		a.quitting = nil
		return
	}
	if !slices.ContainsFunc(a.windows, func(w *appWindow) bool { return !w.wb.canCloseImmediately() }) {
		return
	}
	e.PreventDefault()
	a.quitting = &quitPlan{approvals: make(map[*appWindow]quitApproval)}
	a.advanceQuit(a.quitting)
}

func (a *App) advanceQuit(plan *quitPlan) {
	if a.quitting != plan || plan.waiting != nil {
		return
	}
	if next := a.nextQuitWindow(plan); next != nil {
		a.askQuitWindow(plan, next)
		return
	}
	plan.approvedAll = true
	a.quit()
}

func (a *App) nextQuitWindow(plan *quitPlan) *appWindow {
	for _, w := range a.windows {
		if w.wb.canCloseImmediately() {
			delete(plan.approvals, w)
			continue
		}
		if approval, ok := plan.approvals[w]; ok && approval.valid() {
			continue
		}
		return w
	}
	return nil
}

func (a *App) askQuitWindow(plan *quitPlan, w *appWindow) {
	plan.waiting = w
	a.focus(w)
	w.wb.askQuitApproval(func(approval quitApproval) {
		if a.quitting == plan && plan.waiting == w {
			plan.approvals[w] = approval
			plan.waiting = nil
			a.advanceQuit(plan)
		}
	}, func() {
		if a.quitting == plan {
			a.quitting = nil
		}
	})
}

func (w *Workbench) askQuitApproval(approved func(quitApproval), canceled func()) {
	w.updateLive(func() {
		w.requestClose(&closeRequest{saveSession: true, approve: approved, cancel: canceled})
	})
}

func (w *Workbench) approveQuit(req *closeRequest) {
	ids := slices.Clone(req.ids)
	dirty := w.dirtyTabsForClose(ids)
	revisions := make([]reloadSnapshot, len(dirty))
	for i, id := range dirty {
		revisions[i] = snapshotReload(w.tab(id))
	}
	req.approve(quitApproval{
		valid: func() bool { return w.quitApprovalValid(ids, dirty, revisions) },
		commit: func() {
			// Native OnClose calls shutdown, which flushes the now empty
			// draft snapshots and closes the owners synchronously.
			w.finalizeClose(req)
			w.allowClose = true
		},
	})
}

func (w *Workbench) quitApprovalValid(ids, dirty []int, revisions []reloadSnapshot) bool {
	if w.pendingClose() != nil || !slices.Equal(ids, w.tabIDs()) || w.closeBlockedByIO(ids) ||
		!slices.Equal(dirty, w.dirtyTabsForClose(ids)) {
		return false
	}
	for i, id := range dirty {
		before, now := revisions[i], snapshotReload(w.tab(id))
		if !sameAutoSaveRevision(before, now) || before.deleted != now.deleted ||
			before.conflict != now.conflict || before.force != now.force {
			return false
		}
	}
	return true
}
