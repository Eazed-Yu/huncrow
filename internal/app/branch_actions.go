package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func branchMenuButton(c *ui.Context, p *theme.Palette, item menuEntry) ui.Element {
	e := ui.ButtonBase(c).Row().Height(theme.MenuRowHeight).Padding(0, theme.Space8).
		Gap(theme.Space8).Justify(ui.Start).Radius(theme.RadiusS).Label(item.Label)
	color := p.Text
	setButtonDisabled(e, item.Disabled)
	switch {
	case item.Disabled:
		color = p.Text3
	case item.Danger:
		color = p.Deleted
	}

	if item.Checked {
		e.Background(p.Select)
		color = p.AccentText
	} else if !item.Disabled && (e.Hovered() || e.Pressed()) {
		e.Background(p.Hover)
	}
	e.Children(func() {
		if item.Icon != nil {
			iconColor := color
			if !item.Disabled && item.Tint.A > 0 {
				iconColor = item.Tint
			}
			ui.Icon(c, item.Icon).FontSize(theme.IconSmall).TextColor(iconColor)
		}
		label := ui.Text(c, item.Label).FontSize(theme.FontUI).TextColor(color).SingleLine().MinWidth(0)
		if item.Note != "" {
			label.Tooltip(item.Note)
		}
	})
	return e
}

func (w *Workbench) branchActions(c *ui.Context, p *theme.Palette) {
	g := &w.git
	disabled := g.repo == nil || !g.loaded || g.writeBlocked()
	note := ""
	if g.integrationBlocked() {
		note = locales.GitOperationInProgress()
	}
	commands := []struct {
		id, label  string
		icon       *ui.SVG
		integrates bool
	}{
		{"git.newBranch", locales.BranchNew(), icons.NewBranch, false},
		{"git.checkoutRevision", locales.GitCheckoutRevision(), icons.Commit, true},
		{"git.updateWithOptions", locales.GitUpdateOptions(), icons.Sync, true},
		{"git.push", locales.GitPushMenu(), icons.Push, true},
	}
	ui.Column(c.Key("branch-operations")).Padding(theme.Space4).AlignItems(ui.Stretch).Children(func() {
		for _, cmd := range commands {
			item := menuEntry{Label: cmd.label, Icon: cmd.icon, Disabled: disabled || cmd.integrates && note != ""}
			if cmd.integrates {
				item.Note = note
			}
			branchMenuButton(c.Key(cmd.id), p, item).OnClick(func() {
				w.branches.open = false
				if cmd.id == "git.checkoutRevision" {
					w.openRevisionForm()
				} else {
					w.run(cmd.id)
				}
			})
		}
	})
}

func (b *branchPicker) moveSub(items []menuEntry, delta int) {
	at := b.subSel
	if at < 0 && delta < 0 {
		at = 0
	}
	for i := 1; i <= len(items); i++ {
		next := ((at+i*delta)%len(items) + len(items)) % len(items)
		if !items[next].Disabled {
			b.subSel = next
			return
		}
	}
}

func (w *Workbench) branchSubmenu(c *ui.Context, p *theme.Palette, panel ui.Element) {
	b := &w.branches
	it := b.sub
	items := w.branchSubmenuEntries(it)
	if b.subSel < 0 || b.subSel >= len(items) {
		b.subSel = -1
		b.moveSub(items, 1)
	}
	run := func(item menuEntry) {
		if !item.Disabled {
			b.open = false
			item.Do()
		}
	}
	back := func() {
		b.sub = branchItem{}
		b.input.Focus(c)
	}
	ui.Row(c.Key("branch-submenu-title")).Focusable().AutoFocus().Children(func() {
		branchMenuButton(c.Key("branch-back"), p, menuEntry{Label: it.name(), Icon: icons.ArrowLeft}).
			Grow(1).OnClick(back)
	})
	panel.OnShortcut(0, ui.KeyLeft, back).
		OnShortcut(0, ui.KeyDown, func() { b.moveSub(items, 1) }).
		OnShortcut(0, ui.KeyUp, func() { b.moveSub(items, -1) }).
		OnShortcut(0, ui.KeyEnter, func() {
			if b.subSel >= 0 {
				run(items[b.subSel])
			}
		})
	ui.Scroll(c.Key("branch-submenu")).MaxHeight(theme.BranchListMax).Padding(theme.Space4).AlignItems(ui.Stretch).
		Children(func() {
			for i, item := range items {
				item.Checked = i == b.subSel
				branchMenuButton(c.Key(i), p, item).OnClick(func() { run(item) })
			}
		})
}

func (w *Workbench) branchSubmenuEntries(it branchItem) []menuEntry {
	g := &w.git
	br, name, rev := it.branch, it.name(), it.ref()
	blocked, busy := g.integrationBlocked(), g.writeBlocked()
	active := g.status.Branch
	if g.status.Detached {
		active = ""
	}
	integration := func(icon *ui.SVG, label string, disabled bool, run func()) menuEntry {
		item := menuEntry{Icon: icon, Label: label, Disabled: disabled || busy || blocked, Do: run}
		if blocked {
			item.Note = locales.GitOperationInProgress()
		}
		return item
	}
	newBranch := menuEntry{Icon: icons.NewBranch, Label: locales.GitBranchFrom(), Disabled: busy, Do: func() { w.openBranchForm(rev, "") }}
	compare := menuEntry{Icon: icons.Diff, Label: locales.GitBranchCompare(), Disabled: g.status.Head == "" || it.tag.Name != "" && it.tag.Commit == "",
		Do: func() { w.openGitComparison("HEAD", rev, branchLabel(g.status), name) }}
	merge := integration(icons.Branch, locales.GitBranchMergeCurrent(), it.tag.Name != "" && it.tag.Commit == "",
		func() { w.mergeGitRef(rev, gitx.MergeOptions{}) })
	checkout := integration(icons.Check, locales.GitCheckout(), it.tag.Name != "" && it.tag.Commit == "",
		func() { w.chooseBranch(it) })
	rebase := integration(icons.Branch, locales.GitBranchRebaseCurrent(), false, func() {
		w.rebaseGitRef("", rev)
	})
	if it.tag.Name != "" {
		checkout.Label = locales.GitCheckoutCommit()
		return []menuEntry{
			checkout, merge, compare,
			integration(icons.Push, locales.GitTagPush(), false, func() { w.openTagPush(name) }),
			{Icon: icons.Delete, Label: locales.GitTagDelete(), Danger: true, Disabled: busy, Do: func() { w.askDeleteTag(name) }},
		}
	}
	if br.Remote {
		return w.hostingBranchEntries([]menuEntry{
			checkout, newBranch, compare, rebase, merge,
			{Icon: icons.Delete, Label: locales.GitBranchDeleteRemote(), Danger: true, Disabled: busy, Do: func() { w.askDeleteBranch(it) }},
		}, strings.TrimPrefix(name, it.remote+"/"))
	}
	push := integration(icons.Push, locales.GitPushMenu(), false, func() { w.openPushForm(name, false) })
	rename := menuEntry{Icon: icons.Edit, Label: locales.GitBranchRename(), Disabled: busy, Do: func() { w.openBranchForm("", name) }}
	upstream := menuEntry{Icon: icons.Remote, Label: locales.GitBranchUpstream(), Disabled: busy,
		Do: func() { w.openUpstreamForm(br.Name, br.Upstream, nil) }}
	if br.Current {
		newBranch.Label = locales.BranchNew()
		return w.hostingBranchEntries([]menuEntry{newBranch, push, rename, upstream}, name)
	}
	return w.hostingBranchEntries([]menuEntry{
		checkout, newBranch,
		integration(icons.Branch, locales.GitBranchRebaseCheckout(), active == "", func() { w.rebaseGitRef(br.Name, "refs/heads/"+active) }),
		compare, rebase, merge, push, upstream, rename,
		{Icon: icons.Delete, Label: locales.GitBranchDelete(), Danger: true, Disabled: busy, Do: func() { w.askDeleteBranch(it) }},
	}, name)
}

func (w *Workbench) chooseBranch(it branchItem) {
	g := &w.git
	if it.branch.Current {
		w.branches.sub, w.branches.subSel = it, -1
		return
	}
	if g.repo == nil || g.writeBlocked() || g.integrationBlocked() || it.header != "" {
		return
	}
	w.branches.open = false
	if it.tag.Name != "" {
		if it.tag.Commit != "" {
			w.confirmRevision(it.ref(), it.tag.Name)
		}
		return
	}
	target := gitx.CheckoutTarget{Branch: it.branch.Name}
	if it.branch.Remote {
		// The selected remote name was resolved while reading the list.
		target.Branch = strings.TrimPrefix(it.branch.Name, it.remote+"/")
		target.RemoteBranch = it.ref()
	}
	w.checkoutBranch(target, "", false)
}

func (w *Workbench) mergeGitRef(ref string, options gitx.MergeOptions) {
	rs := w.git.repoState
	w.startGitMutationFor(rs, "merge", true, func(ctx context.Context, repo *gitx.Repo) error {
		return repo.Merge(ctx, ref, options)
	}, func(err error) {
		if w.git.isActiveRepoState(rs) {
			w.gitIntegrationDone(err, "merge", locales.GitMergeDone())
		}
	})
}

func (w *Workbench) rebaseGitRef(branch, onto string) {
	rs := w.git.repoState
	w.startGitMutationFor(rs, "rebase", true, func(ctx context.Context, repo *gitx.Repo) error {
		if branch == "" {
			return repo.Rebase(ctx, onto)
		}
		return repo.RebaseBranch(ctx, branch, onto)
	}, func(err error) {
		if w.git.isActiveRepoState(rs) {
			w.gitIntegrationDone(err, "rebase", locales.GitRebaseDone())
		}
	})
}
