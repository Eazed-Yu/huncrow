package app

import (
	"strings"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/keymap"
	"github.com/Licoy/huncrow/locales"
	"github.com/egoist/mygo/ui"
)

func (w *Workbench) focusGitLogFilter() {
	w.showGitLog()
	w.git.log.focusTable, w.git.log.focusFilter = false, true
}

func (w *Workbench) gitScopedKeys(c *ui.Context, handle *ui.Handle, scope string) {
	if w.keys == nil {
		return
	}
	for _, binding := range w.keys.Bindings() {
		if binding.When != scope {
			continue
		}
		chord, err := keymap.Parse(binding.Keys, w.goos)
		if err != nil || len(chord) != 1 {
			continue
		}
		if mods, key, ok := uiKey(chord[0]); ok {
			handle.OnShortcut(c, mods, key, func() { w.run(binding.Action) })
		}
	}
}

func (w *Workbench) gitActionEntries() []gitLogEntry {
	if w.bottomOpen && w.section == sectionGitLog {
		return w.git.log.selectedEntries(w.gitLogSingleRepo())
	}
	g := &w.git
	i := *keyboardRows(&g.historyList)
	if i >= 0 && i < len(g.graphRows) {
		row := g.graphRows[i]
		for _, cm := range g.history {
			if cm.Hash == row.hash {
				return []gitLogEntry{{repo: g.repoState, commit: cm}}
			}
		}
	}
	return nil
}

func (w *Workbench) gitActionCommits() []gitx.LogCommit {
	return gitLogEntryCommits(w.gitActionEntries())
}

func (w *Workbench) runGitLogAction(id string) {
	if strings.HasPrefix(id, "rebase.") {
		e := w.git.log.rebase
		if e == nil || w.form != e.dialog {
			return
		}
		i := e.selected()
		switch id {
		case "rebase.moveUp":
			e.move(i, i-1)
		case "rebase.moveDown":
			e.move(i, i+1)
		default:
			for j, item := range gitRebaseActions {
				if item.id == id {
					e.set(i, gitx.RebaseAction(j))
					break
				}
			}
		}
		return
	}
	entries := w.gitActionEntries()
	if len(entries) == 0 {
		return
	}
	fallback := w.gitLogSingleRepo()
	if fallback == nil {
		fallback = w.git.repoState
	}
	rs, sameRepo := commonEntryRepo(entries, fallback)
	if !sameRepo {
		w.toast(locales.GitLogMixedRepos())
		return
	}
	commits := gitLogEntryCommits(entries)
	check := w.requestGitCommitCheckFor(rs, commits)
	if check != nil && check.details == nil {
		w.git.log.menuAction = id
		return
	}
	w.runCheckedGitLogActionFor(rs, id, commits, check)
}

func (w *Workbench) runCheckedGitLogAction(id string, commits []gitx.LogCommit, check *gitCommitCheck) {
	rs := w.gitLogSingleRepo()
	if rs == nil {
		rs = w.git.repoState
	}
	w.runCheckedGitLogActionFor(rs, id, commits, check)
}

func (w *Workbench) runCheckedGitLogActionFor(rs *repoState, id string, commits []gitx.LogCommit, check *gitCommitCheck) {
	for _, item := range w.gitCommitEntriesFor(rs, commits, check) {
		if item.Action == id {
			if !item.Disabled {
				item.Do()
			} else if item.Note != "" {
				w.toast(item.Note)
			}
			return
		}
	}
}
