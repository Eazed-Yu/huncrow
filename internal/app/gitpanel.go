package app

import (
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/fileicons"
	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// markColor is the color of a change of kind.
func markColor(p *theme.Palette, kind markKind) ui.Color {
	switch kind {
	case markAdded:
		return p.Added
	case markDeleted, markConflict:
		return p.Deleted
	}
	return p.Modified
}

// markName names a file's letter for assistive technology, and in its
// tooltip.
func markName(m gitMark) string {
	switch m.letter {
	case "A":
		return locales.GitStatusAdded()
	case "D":
		return locales.GitStatusDeleted()
	case "R":
		return locales.GitStatusRenamed()
	case "U":
		return locales.GitStatusUntracked()
	case "!":
		return locales.GitStatusConflict()
	}
	return locales.GitStatusModified()
}

// relTime is how long ago t was, as the last commit's row tells it.
func relTime(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return locales.TimeJustNow()
	case d < time.Hour:
		return locales.TimeMinutesAgo(int(d / time.Minute))
	case d < 24*time.Hour:
		return locales.TimeHoursAgo(int(d / time.Hour))
	case d < 30*24*time.Hour:
		return locales.TimeDaysAgo(int(d / (24 * time.Hour)))
	}
	return t.Format(time.DateOnly)
}

// gitChangeCount is the count of changes the rail's badge shows.
func (w *Workbench) gitChangeCount() int {
	if w.git.repo == nil || !w.git.loaded {
		return 0
	}
	return len(w.git.status.Files)
}

// gitView is the Git view: the branch, the changes and the commit box, or
// why there are none.
func (w *Workbench) gitView(c *ui.Context, p *theme.Palette) {
	g := &w.git
	switch {
	case w.ws == nil:
		emptyState(c, p, icons.Git, locales.GitEmptyTitle(), locales.GitEmptyHint())
		return
	case g.failure == gitMissing:
		gitNotice(c, p, icons.Git, locales.GitMissingTitle(), locales.GitMissingHint(), func() {
			w.gitSetupButtons(c, p)
		})
		return
	case g.failure == gitTooOld:
		gitNotice(c, p, icons.Git, locales.GitTooOldTitle(), locales.GitTooOldHint(g.failMsg), func() {
			w.gitSetupButtons(c, p)
		})
		return
	case g.failure == gitNotRepo:
		gitNotice(c, p, icons.Repo, locales.GitNotRepoTitle(), locales.GitNotRepoHint(), func() {
			b := textButton(c.Key("git-init"), p, locales.GitInit(), buttonPrimary)
			if g.busy {
				b.Disabled(true)
			}
			b.OnClick(w.initRepo)
		})
		return
	case g.failure == gitBroken:
		gitNotice(c, p, icons.Warning, locales.GitReadFailed(), g.failMsg, nil)
		return
	case g.repo == nil || !g.loaded:
		if g.readErr != "" {
			gitNotice(c, p, icons.Warning, locales.GitReadFailed(), g.readErr, nil)
			return
		}
		gitNotice(c, p, icons.Git, locales.GitLoading(), "", nil)
		return
	}
	ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		w.branchCard(c, p)
		w.gitSummary(c, p)
		if len(g.rows) == 0 {
			ui.Column(c).Grow(1).MinHeight(0).Center().Padding(theme.Space24).Children(func() {
				ui.Text(c, locales.GitNoChanges()).FontSize(theme.FontSmall).TextColor(p.Text3).TextAlign(ui.Center)
			})
		} else {
			w.gitList(c, p)
		}
		w.commitBox(c, p)
	})
	// The last commit's time tells how long ago it was.
	c.After(time.Minute)
}

// gitNotice fills the Git view with why it has no changes to show, and
// what to do.
func gitNotice(c *ui.Context, p *theme.Palette, icon *ui.SVG, title, hint string, actions func()) {
	ui.Column(c).Grow(1).MinHeight(0).Center().Gap(theme.Space6).Padding(theme.Space24).Children(func() {
		ui.Icon(c, icon).FontSize(theme.EmptyIconSize).TextColor(p.Text3).Margin(0, 0, theme.Space4, 0)
		ui.Text(c, title).FontSize(theme.FontBody).FontWeight(theme.WeightSemibold).TextColor(p.Text2).
			TextAlign(ui.Center)
		if hint != "" {
			ui.Text(c, hint).FontSize(theme.FontSmall).TextColor(p.Text3).TextAlign(ui.Center)
		}
		if actions != nil {
			ui.Column(c).Gap(theme.Space8).Margin(theme.Space10, 0, 0, 0).AlignItems(ui.Stretch).Children(actions)
		}
	})
}

// gitSetupButtons are the buttons of the Git view while Git is missing:
// its download page, and its path in the settings.
func (w *Workbench) gitSetupButtons(c *ui.Context, p *theme.Palette) {
	textButton(c.Key("git-download"), p, locales.GitDownload(), buttonPrimary).OnClick(w.openGitDownload)
	textButton(c.Key("git-set-path"), p, locales.GitSetPath(), buttonNormal).OnClick(w.openGitPathSetting)
}

// branchCard is the branch, how far it is from its upstream, and the
// button exchanging with the remote, or the progress of an exchange.
func (w *Workbench) branchCard(c *ui.Context, p *theme.Palette) {
	g := &w.git
	st := g.status
	card := ui.Row(c).Margin(0, theme.Space10, theme.Space6, theme.Space10).
		Padding(theme.GitCardPad, theme.GitCardPad, theme.GitCardPad, theme.Space10).Gap(theme.Space6).
		Border(theme.Hairline, p.Line).Radius(theme.RadiusL).Background(p.Elev).FontSize(theme.FontUI).
		TextColor(p.Text).Role(ui.RoleGroup).Label(locales.TitleSwitchBranch())
	switch {
	case st.Detached:
	case st.Upstream == "":
		card.Tooltip(locales.GitNotPublished())
	default:
		card.Tooltip(locales.GitTracking(st.Upstream))
	}
	card.Children(func() {
		ui.Icon(c, icons.Branch).FontSize(theme.IconSize).TextColor(p.Text3).Shrink(0)
		ui.Text(c, branchLabel(st)).FontWeight(theme.WeightSemibold).SingleLine().MinWidth(0).Shrink(1)
		if st.Ahead > 0 || st.Behind > 0 {
			var parts []string
			if st.Ahead > 0 {
				parts = append(parts, "↑"+strconv.Itoa(st.Ahead))
			}
			if st.Behind > 0 {
				parts = append(parts, "↓"+strconv.Itoa(st.Behind))
			}
			ui.Text(c, strings.Join(parts, " ")).FontSize(theme.FontCaption).TextColor(p.Text3).SingleLine().
				Shrink(0).Label(locales.GitAheadBehind(st.Ahead, st.Behind))
		}
		ui.Spacer(c)
		if op := g.remote; op != nil {
			progress := op.progress
			if progress == "" {
				progress = remoteRunning(op.kind)
			}
			ui.Text(c, progress).FontSize(theme.FontCaption).TextColor(p.Text3).SingleLine().MinWidth(0).Shrink(1).
				Role(ui.RoleStatus)
			IconButton{Icon: icons.Close, Label: locales.GitCancelRemote()}.Build(c.Key("git-cancel")).
				OnClick(w.cancelRemote)
			return
		}
		if st.Detached {
			return
		}
		kind, icon, label := remoteSync, icons.Sync, locales.GitSync()
		switch {
		case st.Upstream == "":
			kind, icon, label = remotePush, icons.Push, locales.GitPush()
		case st.Behind > 0:
			kind, icon, label = remotePull, icons.Pull, locales.GitPullCount(st.Behind)
		case st.Ahead > 0:
			kind, icon, label = remotePush, icons.Push, locales.GitPushCount(st.Ahead)
		}
		b := ui.ButtonBase(c.Key("git-sync")).Height(theme.SyncButtonH).Padding(0, theme.Space8).Gap(theme.Space4).
			Radius(theme.RadiusS).Border(theme.Hairline, p.Line).Background(p.Base).Shrink(0).Label(label)
		if g.busy {
			b.Disabled(true)
		} else if b.Hovered() || b.Pressed() {
			b.Background(p.Hover.Over(p.Base))
		}
		b.Children(func() {
			ui.Icon(c, icon).FontSize(theme.IconSmall).TextColor(p.Text2)
			ui.Text(c, label).FontSize(theme.FontSmall).TextColor(p.Text).SingleLine()
		})
		b.OnClick(func() { w.runRemote(kind) })
	})
}

// gitSummary is the count of changes, and the button staging them all,
// or unstaging them.
func (w *Workbench) gitSummary(c *ui.Context, p *theme.Palette) {
	g := &w.git
	n := len(g.status.Files)
	ui.Row(c).Padding(theme.Space4, theme.Space16, theme.Space2, theme.Space16).Gap(theme.Space8).
		FontSize(theme.FontCaption).TextColor(p.Text3).Children(func() {
		text := locales.GitNoChanges()
		if n > 0 {
			text = locales.GitChanges(n)
		}
		ui.Text(c, text).SingleLine().MinWidth(0).Shrink(1)
		ui.Spacer(c)
		if n == g.conflicts {
			return
		}
		label := locales.GitStageAll()
		if g.allStaged() {
			label = locales.GitUnstageAll()
		}
		linkButton(c.Key("git-stage-all"), p, label, g.busy).OnClick(w.stageAll)
	})
}

// linkButton is a button of text in the accent, without a frame, as the
// Git view's actions on its summary and its last commit.
func linkButton(c *ui.Context, p *theme.Palette, label string, disabled bool) ui.Element {
	b := ui.ButtonBase(c).Radius(theme.RadiusXS).Padding(0, theme.Space2).Label(label).Disabled(disabled)
	color := p.AccentText
	switch {
	case disabled:
		color = p.Text3
	case b.Hovered() || b.Pressed():
		b.Background(p.Hover)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(theme.FontCaption).FontWeight(theme.WeightSemibold).TextColor(color).SingleLine()
	})
	return b
}

// gitList is the changes, in groups: the conflicts first, then the tracked
// and the untracked files.
func (w *Workbench) gitList(c *ui.Context, p *theme.Palette) {
	g := &w.git
	rows := g.rows
	ui.List(c.Key("git-list"), &g.list, len(rows)).Grow(1).MinHeight(0).Padding(0, theme.Space6, theme.Space6, theme.Space6).
		Label(locales.ViewGit()).Rows(func(row ui.ListRow) {
		r := rows[row.Index]
		if r.group != "" {
			w.gitGroupRow(row, p, r)
		} else {
			w.gitFileRow(row, p, r)
		}
	})
}

func (w *Workbench) gitGroupRow(row ui.ListRow, p *theme.Palette, r gitRow) {
	c := row.Context
	color := p.Text3
	if r.conflict {
		color = p.Deleted
	}
	ui.Row(c).Height(theme.GitGroupHeight).Padding(theme.Space6, theme.Space10, 0, theme.Space10).Role(ui.RoleHeading).
		Children(func() {
			ui.Text(c, r.group).FontSize(theme.FontCaption).FontWeight(theme.WeightSemibold).TextColor(color).SingleLine()
		})
}

// gitFileRow is a changed file's row: its check box, staging it; its icon,
// name and folder, which open its diff; the actions under the pointer;
// and its letter.
func (w *Workbench) gitFileRow(row ui.ListRow, p *theme.Palette, r gitRow) {
	c := row.Context
	g := &w.git
	f := r.file
	mark := markOf(f)
	abs := g.absPath(f.Path)
	name, dir := path.Base(f.Path), path.Dir(f.Path)
	if dir == "." {
		dir = ""
	}
	e := ui.Row(c).Height(theme.GitRowHeight).Padding(0, theme.Space6, 0, theme.Space10).Gap(theme.Space6).
		Radius(theme.RadiusS).FontSize(theme.FontUI).TextColor(p.Text).Label(name)
	hovered := row.Hovered()
	if hovered {
		e.Background(p.Hover)
	}
	e.Children(func() {
		w.stageBox(c, p, f, name)
		ui.Image(c, fileicons.Lookup(name, false, false)).Size(theme.FileIconSize, theme.FileIconSize).Shrink(0)
		title := ui.Text(c, name).TextColor(markColor(p, mark.kind)).SingleLine().MinWidth(0).Shrink(0).
			MaxWidth(theme.TabTitleMax)
		if mark.kind == markDeleted {
			title.Strikethrough()
		}
		ui.Text(c, dir).FontSize(theme.FontCaption).TextColor(p.Text3).SingleLine().MinWidth(0).Shrink(1)
		ui.Spacer(c)
		if hovered {
			if mark.kind != markDeleted {
				IconButton{Icon: icons.OpenFile, Label: locales.GitOpenFile()}.Build(c.Key("open")).
					OnClick(func() { w.openFile(abs, false) })
			}
			if !f.Conflict {
				IconButton{Icon: icons.Discard, Label: locales.GitDiscard(), Danger: true, Disabled: g.busy}.
					Build(c.Key("discard")).OnClick(func() { w.askDiscard([]string{f.Path}) })
			}
		}
		ui.Text(c, mark.letter).Font(theme.CodeFont).FontSize(theme.FontLetter).TextColor(markColor(p, mark.kind)).
			Width(theme.GitLetterWidth).TextAlign(ui.Center).Shrink(0).Label(markName(mark)).Tooltip(markName(mark))
	})
	if e.RowClicked() {
		mode := diffWorking
		if checkOf(f) == ui.CheckOn {
			mode = diffStaged
		}
		w.openDiff(mode, abs, 0)
	}
}

// stageBox is a file's check box: checked once staged, mixed while part
// of its changes are; a click stages or unstages it.
func (w *Workbench) stageBox(c *ui.Context, p *theme.Palette, f gitx.FileStatus, name string) {
	state := checkOf(f)
	pending := w.git.pending[f.Path]
	b := ui.CheckboxStateBase(c.Key("stage"), &state).Size(theme.CheckSize, theme.CheckSize).Shrink(0).Center().
		Radius(theme.RadiusCheck).Border(theme.CheckBorder, p.Text3).Label(locales.GitStageFile(name)).
		Tooltip(locales.GitStageFile(name)).Disabled(pending)
	if state != ui.CheckOff {
		b.Background(p.Accent).BorderColor(p.Accent)
	}
	b.Children(func() {
		switch state {
		case ui.CheckOn:
			ui.Icon(c, icons.Check).FontSize(theme.CheckIcon).TextColor(p.OnAccent)
		case ui.CheckMixed:
			ui.Icon(c, icons.Minus).FontSize(theme.CheckIcon).TextColor(p.OnAccent)
		}
	})
	if b.Changed() {
		w.toggleStage(f)
	}
}

// commitBox is the commit message, the commit button with its menu, and
// the last commit with its undo.
func (w *Workbench) commitBox(c *ui.Context, p *theme.Palette) {
	g := &w.git
	ui.Column(c).Shrink(0).Padding(theme.Space10).Gap(theme.Space8).AlignItems(ui.Stretch).
		BorderWidth(theme.Hairline, 0, 0, 0).BorderColor(p.Line).Children(func() {
		box := ui.Column(c).MinHeight(theme.CommitBoxMin).MaxHeight(theme.CommitBoxMax).AlignItems(ui.Stretch).
			Padding(theme.Space8, theme.Space10).Radius(theme.RadiusL).Background(p.Elev).Border(theme.Hairline, p.Line)
		box.Children(func() {
			keys := ""
			if s := w.shortcut("git.commit"); !s.IsZero() {
				keys = s.Text
			}
			in := ui.TextAreaBase(c.Key("commit-msg"), &g.msg).Bind(&g.msgInput).Grow(1).
				FontSize(theme.FontUI).TextColor(p.Text).Placeholder(locales.GitCommitPlaceholder(keys)).
				PlaceholderColor(p.Text3).Label(locales.GitCommitMessage())
			if in.Focused() {
				box.BorderColor(p.Accent)
			}
			for _, k := range w.keyIdx.commit {
				if in.Shortcut(k.mods, k.key) {
					w.pressCommit(k.km)
				}
			}
		})
		if g.focusMsg {
			g.focusMsg = false
			g.msgInput.Focus()
		}
		ui.Row(c).Gap(theme.Space6).Children(func() {
			w.commitButton(c, p)
			IconButton{Icon: icons.ChevronDown, Label: locales.GitCommitOptions(), Framed: true, Disabled: g.busy}.
				Build(c.Key("commit-more")).PopoverMenuButton(w.commitMenu,
				ui.PopoverMenuButtonOptions{At: ui.AnchorTopEnd, Self: ui.AnchorBottomEnd})
		})
		if g.hasLast {
			w.lastCommit(c, p)
		}
	})
}

// commitButton commits the staged files, or every tracked change when
// none is staged.
func (w *Workbench) commitButton(c *ui.Context, p *theme.Palette) {
	g := &w.git
	label := locales.GitCommitFiles(g.staged)
	switch {
	case g.busy:
		label = locales.GitCommitting()
	case g.staged == 0 && g.tracked > 0:
		label = locales.GitCommitAll(g.tracked)
	}
	disabled := g.busy || g.staged == 0 && g.tracked == 0
	b := ui.ButtonBase(c.Key("commit")).Height(theme.CommitButtonH).Grow(1).MinWidth(0).Justify(ui.Center).
		Gap(theme.Space6).Radius(theme.RadiusM).Background(p.Accent).Label(label).Disabled(disabled)
	color := p.OnAccent
	switch {
	case disabled:
		b.Background(p.Hover)
		color = p.Text3
	case b.Hovered() || b.Pressed():
		b.Background(p.Hover.Over(p.Accent))
	}
	if s := w.shortcut("git.commit"); !s.IsZero() {
		b.Tooltip(locales.TooltipWithShortcut(label, s.Text))
	}
	b.Children(func() {
		ui.Icon(c, icons.Check).FontSize(theme.IconSize).TextColor(color)
		ui.Text(c, label).FontSize(theme.FontUI).FontWeight(theme.WeightSemibold).TextColor(color).SingleLine().
			MinWidth(0).Shrink(1)
	})
	b.OnClick(func() { w.commit(commitPlain) })
}

// commitMenu is the menu beside the commit button: committing and
// pushing, amending the last commit, and signing off.
func (w *Workbench) commitMenu(m *ui.Menu) {
	g := &w.git
	none := g.staged == 0 && g.tracked == 0
	if m.Item(locales.GitCommitAndPush()).Disabled(none).Chosen() {
		w.commit(commitAndPush)
	}
	if m.Item(locales.GitAmend()).Disabled(!g.hasLast).Chosen() {
		w.commit(commitAmend)
	}
	if m.Item(locales.GitCommitSignoff()).Disabled(none).Chosen() {
		w.commit(commitSignoff)
	}
}

// lastCommit is the last commit's subject and age, and its undo.
func (w *Workbench) lastCommit(c *ui.Context, p *theme.Palette) {
	g := &w.git
	last := g.last
	ui.Row(c).Gap(theme.Space6).FontSize(theme.FontCaption).TextColor(p.Text3).Children(func() {
		ui.Icon(c, icons.Commit).FontSize(theme.IconSmall).Shrink(0)
		ui.Text(c, locales.GitLastCommit(last.Subject, relTime(last.When, time.Now()))).SingleLine().MinWidth(0).
			Shrink(1).Grow(1).Tooltip(last.Short + " · " + last.Author)
		linkButton(c.Key("git-undo-commit"), p, locales.GitUndoCommit(), g.busy).
			Tooltip(locales.GitUndoCommitLabel()).OnClick(w.undoCommit)
	})
}

// gitMenu is the menu of the Git view's More button: exchanging with the
// remote, and discarding every change.
func (w *Workbench) gitMenu(m *ui.Menu) {
	g := &w.git
	ok := g.repo != nil && g.loaded
	remote := ok && g.remote == nil && !g.status.Detached
	if m.Item(locales.GitFetch()).Disabled(!remote).Chosen() {
		w.runRemote(remoteFetch)
	}
	if m.Item(locales.GitPull()).Disabled(!remote || g.status.Upstream == "").Chosen() {
		w.runRemote(remotePull)
	}
	if m.Item(locales.GitPush()).Disabled(!remote).Chosen() {
		w.runRemote(remotePush)
	}
	m.Separator()
	var files []string
	for _, f := range g.status.Files {
		if !f.Conflict {
			files = append(files, f.Path)
		}
	}
	if m.Item(locales.GitDiscardAll()).Disabled(!ok || g.busy || len(files) == 0).Chosen() {
		w.askDiscard(files)
	}
}
