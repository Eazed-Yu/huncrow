package app

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func (w *Workbench) openWorktreesForm() {
	w.openWorktreesFormFor(w.defaultGitRepo())
}

func (w *Workbench) openWorktreesFormFor(rs *repoState) {
	if rs == nil {
		rs = w.defaultGitRepo()
	}
	if rs == nil || rs.repo == nil {
		return
	}
	d := &formDialog{
		id:             "git-worktrees-dialog",
		title:          locales.GitWorktreesTitle(),
		wide:           true,
		cancelLabel:    locales.ActionCloseTab(),
		repoSelectable: true,
	}
	var trees []gitx.Worktree
	loading := true
	loadTrees := func() {
		gitFormRead(w, d, (*gitx.Repo).Worktrees, func(items []gitx.Worktree, err error) {
			trees, loading = items, false
			if err != nil {
				d.err = gitMessage(err)
			}
		})
	}
	d.onRepoSwitch = func(_ *repoState) {
		trees, loading, d.err = nil, true, ""
		loadTrees()
	}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		w.gitFormRepoField(c, p, d)
		cur := d.repo
		if cur == nil {
			cur = w.git.repoState
		}
		if loading {
			ui.Text(c, locales.GitLoading()).FontSize(theme.FontUI).TextColor(p.Text2)
		}
		ui.Scroll(c.Key("worktree-list")).MaxHeight(theme.MenuMaxHeight).Gap(theme.Space4).AlignItems(ui.Stretch).
			Children(func() {
				for _, tree := range trees {
					w.gitWorktreeRow(c.Key(tree.Path), p, d, cur, tree)
				}
			})
		busy := d.running || cur == nil || cur.writeBlocked()
		ui.Row(c).Gap(theme.Space8).Children(func() {
			setButtonDisabled(textButton(c.Key("worktree-add"), p, locales.GitWorktreeAdd(), buttonPrimary), busy).
				OnClick(func() { w.openAddWorktreeFor(cur) })
			setButtonDisabled(textButton(c.Key("worktree-prune"), p, locales.GitWorktreePrune(), buttonNormal), busy).
				OnClick(func() {
					target := cur
					w.submitGitForm(d, "worktree prune", false, func(ctx context.Context, repo *gitx.Repo) error {
						return repo.PruneWorktrees(ctx)
					}, func() {
						w.toast(locales.GitWorktreePruned())
						w.openWorktreesFormFor(target)
					})
				})
		})
	}
	w.showGitFormFor(rs, d)
	loadTrees()
}

func describeWorktree(tree gitx.Worktree) string {
	branch := tree.Branch
	if tree.Detached {
		branch = tree.Head[:min(7, len(tree.Head))]
	}
	parts := []string{branch}
	if tree.Main {
		parts = append(parts, locales.GitWorktreeMain())
	}
	if tree.Locked {
		parts = append(parts, locales.GitWorktreeLocked())
	}
	if tree.Prunable {
		parts = append(parts, locales.GitWorktreePrunable())
	}
	return strings.Join(parts, " · ")
}

func (w *Workbench) gitWorktreeRow(c *ui.Context, p *theme.Palette, d *formDialog, rs *repoState, tree gitx.Worktree) {
	ui.Row(c).Padding(theme.Space6).Gap(theme.Space6).AlignItems(ui.Center).
		Background(p.Base).Radius(theme.RadiusM).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, tree.Path).FontSize(theme.FontUI).TextColor(p.Text).SingleLine().Tooltip(tree.Path)
			ui.Text(c, describeWorktree(tree)).FontSize(theme.FontSmall).TextColor(p.Text2).SingleLine()
		})
		IconButton{Icon: icons.NewWindow, Label: locales.GitCloneNewWindow(),
			Disabled: w.host == nil || tree.Prunable || d.running}.Build(c.Key("open-new")).OnClick(func() {
			w.host.openFolderInNewWindow(tree.Path)
		})
		w.worktreeActions(c, d, rs, tree)
	})
}

func (w *Workbench) worktreeActions(c *ui.Context, d *formDialog, rs *repoState, tree gitx.Worktree) {
	label, icon := locales.GitWorktreeLock(), icons.Pin
	if tree.Locked {
		label, icon = locales.GitWorktreeUnlock(), icons.Close
	}
	busy := rs == nil || rs.writeBlocked() || d.running
	open := w.ws != nil && filepath.Clean(w.ws.Root()) == filepath.Clean(tree.Path) ||
		w.host != nil && w.host.folderOpenElsewhere(w, tree.Path)
	IconButton{Icon: icon, Label: label, Disabled: busy || tree.Main || tree.Prunable}.
		Build(c.Key("worktree-lock")).OnClick(func() {
		w.submitGitForm(d, "worktree lock", false, func(ctx context.Context, repo *gitx.Repo) error {
			return repo.LockWorktree(ctx, tree.Path, !tree.Locked)
		}, func() { w.openWorktreesFormFor(rs) })
	})
	IconButton{Icon: icons.Delete, Label: locales.GitWorktreeDelete(), Danger: true, Disabled: busy || tree.Main || tree.Locked || open}.
		Build(c.Key("worktree-delete")).OnClick(func() { w.askRemoveWorktree(d, tree.Path, false) })
}

func (w *Workbench) askRemoveWorktree(d *formDialog, path string, force bool) {
	title := locales.GitWorktreeDeleteAsk(path)
	if force {
		title = locales.GitWorktreeForceAsk(path)
	}
	w.ask = &askRequest{title: title, confirm: locales.GitWorktreeDelete(), danger: true, open: true, do: func() {
		open := w.ws != nil && filepath.Clean(w.ws.Root()) == filepath.Clean(path) ||
			w.host != nil && w.host.folderOpenElsewhere(w, path)
		if w.form == d && !open {
			w.removeGitWorktree(d, path, force)
		}
	}}
}

func (w *Workbench) removeGitWorktree(d *formDialog, path string, force bool) {
	rs := d.repo
	if rs == nil {
		rs = w.git.repoState
	}
	gen := rs.gen
	d.running = w.startGitMutationFor(rs, "worktree remove", false, func(ctx context.Context, repo *gitx.Repo) error {
		return repo.RemoveWorktree(ctx, path, force)
	}, func(err error) {
		d.running = false
		if !w.git.repoValid(rs, gen) {
			return
		}
		if err == nil {
			w.toast(locales.GitWorktreeDeleted())
			w.openWorktreesFormFor(rs)
			return
		}
		message := gitMessage(err)
		switch {
		case !force && strings.Contains(message, "contains modified or untracked files"):
			w.askRemoveWorktree(d, path, true)
		default:
			d.err = message
			w.gitFailed(err, "worktree remove")
		}
	})
}

type addWorktreeForm struct {
	path, branch, newName, base string
	choices                     []string
	newBranch, picking          bool
}

func (w *Workbench) openAddWorktree() {
	w.openAddWorktreeFor(w.git.repoState)
}

func (w *Workbench) openAddWorktreeFor(rs *repoState) {
	if rs == nil {
		rs = w.git.repoState
	}
	s := &addWorktreeForm{}
	d := &formDialog{id: "git-worktree-add-dialog", title: locales.GitWorktreeAddTitle(), primary: locales.GitCreateRef(),
		cancel: func() { w.openWorktreesFormFor(rs) }, disabled: true}
	d.rules = []formRule{
		{&s.path, func() string { return validateGitDirectory(s.path) }},
		{&s.newName, func() string {
			if s.newBranch {
				return formRequired(s.newName)
			}
			return ""
		}},
		{&s.branch, func() string {
			if !s.newBranch {
				return formRequired(s.branch)
			}
			return ""
		}},
	}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		w.gitDirectoryField(c.Key("worktree-directory"), p, d, locales.GitWorktreePath(), &s.path, &s.picking, true)
		d.check(c.Key("worktree-new-branch"), p, locales.GitWorktreeNewBranch(), &s.newBranch, false)
		if s.newBranch {
			d.field(c, p, "worktree-branch-name", locales.GitBranchName(), &s.newName, false)
			d.field(c, p, "worktree-base", locales.GitWorktreeStart(), &s.base, false)
		} else {
			selectControl(c.Key("worktree-branch"), p, locales.GitWorktreeBranch(), &s.branch, s.choices, func(b string) string { return b },
				d.running || len(s.choices) == 0).OnChange(func() { d.edit(&s.branch) })
		}
	}
	d.submit = func() {
		name := s.branch
		if s.newBranch {
			name = s.newName
		}
		path, branch, base, create := strings.TrimSpace(s.path), strings.TrimSpace(name), strings.TrimSpace(s.base), s.newBranch
		w.submitGitForm(d, "worktree add", false, func(ctx context.Context, repo *gitx.Repo) error {
			return repo.AddWorktree(ctx, path, branch, create, base)
		}, func() {
			w.toast(locales.GitWorktreeAdded())
			w.openWorktreesFormFor(rs)
		})
	}
	w.showGitFormFor(rs, d)
	gitFormRead(w, d, (*gitx.Repo).Branches, func(branches []gitx.Branch, err error) {
		if err != nil {
			d.err = gitMessage(err)
			return
		}
		for _, branch := range branches {
			if !branch.Remote && !branch.Current {
				s.choices = append(s.choices, branch.Name)
			}
		}
		s.branch = firstOr(s.choices, "")
		s.newBranch = s.branch == ""
		d.disabled = false
	})
}
