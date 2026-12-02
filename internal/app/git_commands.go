package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func gitActionLabel(label string) string { return locales.GitActionLabel(label) }

func (w *Workbench) focusGitCommit() {
	w.showView(viewGit)
	w.git.focusMsg = true
}

func (w *Workbench) gitCaretChange(do func(*gitGutterPopup)) {
	if t := w.activeTab(); t != nil && t.st != nil {
		w.readGutterChange(t, t.st.CursorPos().Line, func(change *gitGutterPopup) {
			if change != nil && w.activeTab() == t {
				do(change)
			}
		})
	}
}

func (w *Workbench) navigateGitChange(cmd editor.Command) {
	if t := w.activeTab(); t != nil && t.diff != nil && t.diff.st != nil {
		t.diff.st.Run(cmd)
		return
	}
	w.gitGutter = nil
	w.runEditor(cmd)
}

func (w *Workbench) rollbackGit() {
	if w.git.changesFocused {
		w.rollbackGitChanges(w.selectedGitChanges())
		return
	}
	t := w.activeTab()
	if t != nil && t.diff != nil && t.diff.st != nil && t.diff.mode == diffWorking {
		if i, inside := t.diff.st.CurrentHunk(); inside {
			hunks := t.diff.st.Hunks()
			if i < len(hunks) {
				h := hunks[i]
				w.applyDiffLines(t, revertLines, hunkSelection(h), &h)
			}
		}
		return
	}
	w.gitCaretChange(w.revertGutterChange)
}

func (w *Workbench) showGitDiffCommand() {
	if files := w.selectedGitChanges(); w.git.changesFocused && len(files) != 0 {
		w.showGitChangeDiffs(files)
		return
	}
	if t := w.activeTab(); t != nil && t.kind == kindText {
		w.openDiff(diffWorking, t.path, t.st.CursorPos().Line)
	} else if len(w.git.changesSelection.paths) != 0 {
		w.showGitChangeDiffs(w.selectedGitChanges())
	}
}

func (w *Workbench) openGitQuickMenu() {
	if w.gitQuickMenuOpen {
		w.closePopupMenu()
		w.gitQuickMenuOpen = false
		return
	}
	g := &w.git
	ready := g.repo != nil && g.loaded
	rollback, showDiff := w.rollbackGit, w.showGitDiffCommand
	if g.changesFocused {
		files := w.selectedGitChanges()
		rollback = func() { w.rollbackGitChanges(files) }
		showDiff = func() { w.showGitChangeDiffs(files) }
	}
	w.gitGutter = nil
	entries := []menuEntry{
		{Icon: icons.Commit, Label: locales.GitCommitMenu(), Shortcut: w.shortcut("git.focusCommit").Text, Disabled: !ready, Do: w.focusGitCommit},
	}
	entries = append(entries, w.gitOperationMenuEntries()...)
	entries = append(entries,
		menuEntry{Sep: true},
		menuEntry{Icon: icons.Discard, Label: locales.GitRollbackMenu(), Shortcut: w.shortcut("git.rollback").Text, Danger: true, Disabled: !ready || g.busy, Do: rollback},
		menuEntry{Icon: icons.Diff, Label: locales.GitShowDiff(), Shortcut: w.shortcut("git.showChangesDiff").Text, Disabled: !ready, Do: showDiff},
		menuEntry{Icon: icons.Git, Label: locales.ViewGit(), Shortcut: w.shortcut("view.git").Text, Do: func() { w.showView(viewGit) }},
	)
	b := w.gitMenuAnchor
	w.openContextMenu(b.X+(b.W-theme.MenuMinWidth)/2, b.Y+theme.TitleBarHeight, entries)
	w.gitQuickMenuOpen = true
	w.menu.onClose = func() { w.gitQuickMenuOpen = false }
}

func (w *Workbench) gitOperationMenuEntries() []menuEntry {
	return []menuEntry{
		w.gitMenuAction("git.push", locales.GitPushMenu(), icons.Push),
		{Sep: true},
		w.gitMenuAction("git.updateWithOptions", locales.GitUpdateOptions(), icons.Sync),
		w.gitMenuAction("git.pull", locales.GitPull(), icons.Pull),
		w.gitMenuAction("git.fetch", locales.GitFetch(), icons.Remote),
		{Sep: true},
		{Icon: icons.Branch, Label: locales.GitBranchesMenu(), Shortcut: w.shortcut("git.branches").Text, Do: w.toggleBranches},
		w.gitMenuAction("git.newBranch", locales.BranchNew(), icons.NewBranch),
		w.gitMenuAction("git.merge", locales.GitMergeDialog(), icons.Branch),
		w.gitMenuAction("git.stash", locales.GitStashChanges(), icons.Recent),
		w.gitMenuAction("git.manageRemotes", locales.GitManageRemotes(), icons.Remote),
		w.gitMenuAction("git.worktrees", locales.GitWorktrees(), icons.Repo),
		w.gitMenuAction("git.clone", locales.GitClone(), icons.Pull),
	}
}

func (w *Workbench) gitActionDisabled(action string) (disabled bool, reason string) {
	g := &w.git
	ready := g.repo != nil && g.loaded
	switch action {
	case "git.push", "git.pull", "git.update", "git.updateWithOptions", "git.merge", "git.checkoutRevision":
		if g.integrationBlocked() {
			return true, locales.GitOperationInProgress()
		}
		return !ready || g.writeBlocked(), ""
	case "git.stash":
		return !ready || g.writeBlocked() || len(g.status.Files) == 0, ""
	case "git.fetch", "git.newBranch":
		return !ready || g.writeBlocked(), ""
	case "git.manageRemotes", "git.worktrees":
		return !ready, ""
	}
	return false, ""
}

func (w *Workbench) gitMenuAction(id, label string, icon *ui.SVG) menuEntry {
	disabled, reason := w.gitActionDisabled(id)
	return menuEntry{Label: label, Icon: icon, Shortcut: w.shortcut(id).Text, Disabled: disabled, InlineNote: reason,
		Do: func() { w.run(id) }}
}
