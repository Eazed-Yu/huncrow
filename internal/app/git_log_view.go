package app

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func (w *Workbench) gitLogView(c *ui.Context, p *theme.Palette) {
	s := &w.git.log
	rs := w.gitLogRepo()
	if rs == nil || rs.repo == nil {
		emptyState(c, p, icons.Repo, locales.GitNotRepoTitle(), "")
		return
	}
	if !s.debounce.IsZero() {
		if delay := time.Until(s.debounce); delay > 0 {
			c.After(delay)
		} else {
			if s.dirty {
				w.loadGitLogMetadata()
			}
			w.loadGitLog(true, true)
		}
	} else if s.dirty || !s.loaded && !s.loading {
		w.loadGitLog(true, false)
		w.loadGitLogMetadata()
	}
	// ui.SplitPercent takes percentages; anything outside (1, 99) is unset
	// or a stale fraction and falls back to the default.
	if s.state.BranchRatio <= 1 || s.state.BranchRatio >= 99 {
		s.state.BranchRatio = theme.GitLogBranchRatio
	}
	if s.state.DetailRatio <= 1 || s.state.DetailRatio >= 99 {
		s.state.DetailRatio = theme.GitLogDetailRatio
	}
	root := ui.Column(c.Key("git-log")).Bind(&s.pane).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Clip()
	s.focused = s.pane.FocusWithin(c)
	w.gitScopedKeys(c, &s.pane, "gitLogFocus")
	root.Children(func() {
		w.gitLogFilters(c, p)
		ui.SplitPercent(c.Key("git-log-branch-split"), &s.state.BranchRatio,
			func() { w.gitLogBranches(c, p) },
			func() {
				ui.SplitPercent(c.Key("git-log-detail-split"), &s.state.DetailRatio,
					func() { w.gitLogTable(c, p) },
					func() { w.gitLogDetails(c, p) }).
					Grow(1).MinWidth(0).MinHeight(0).SplitReset(theme.GitLogDetailRatio)
			}).Grow(1).MinWidth(0).MinHeight(0).SplitReset(theme.GitLogBranchRatio)
	})
}

func (w *Workbench) gitLogBranches(c *ui.Context, p *theme.Palette) {
	s := &w.git.log
	if s.collapsed == nil {
		s.collapsed = map[string]bool{}
	}
	b := branchPicker{branches: s.metadata.branches, tags: s.metadata.tags, remotes: s.metadata.remotes, collapsed: s.collapsed}
	items := append([]branchItem{{id: "all"}, {id: "head"}}, b.branchItems()...)
	listTheme(c, p).Children(func() {
		ui.List(c.Key("git-log-branches"), &s.branchesList, len(items)).Grow(1).MinHeight(0).
			Label(locales.GitLogBranches()).ItemKey(func(i int) any { return items[i].id }).
			Rows(func(row ui.ListRow) { w.gitLogBranchRow(row.Context, p, items[row.Index]) })
	})
}

func (w *Workbench) gitLogBranchRow(c *ui.Context, p *theme.Palette, it branchItem) {
	s := &w.git.log
	e := menuEntry{}
	switch {
	case it.id == "all":
		e.Label, e.Icon, e.Checked = locales.GitLogAll(), icons.Repo, !s.state.Head && len(s.state.Refs) == 0
		e.Do = func() { s.state.Refs, s.state.Head = nil, false; w.gitLogFilterChanged() }
	case it.id == "head":
		e.Label, e.Icon, e.Checked = "HEAD", icons.Commit, s.state.Head
		e.Do = func() { s.state.Refs, s.state.Head = nil, true; w.gitLogFilterChanged() }
	case it.header != "":
		e.Label, e.Icon = it.header, icons.ChevronDown
		if s.collapsed[it.id] {
			e.Icon = icons.ChevronRight
		}
		e.Do = func() { s.collapsed[it.id] = !s.collapsed[it.id] }
	default:
		e.Label, e.Icon, e.Checked = it.name(), icons.Branch, slices.Contains(s.state.Refs, it.ref())
		if it.tag.Name != "" {
			e.Icon = icons.KindField
		}
	}
	button := branchMenuButton(c.Key(it.id), p, e).AlignSelf(ui.Stretch)
	if e.Do != nil {
		button.OnClick(e.Do)
		return
	}
	button.Margin(0, 0, 0, theme.Space12)
	if button.DoubleClicked() {
		services := c.Services()
		w.chooseBranch(it)
		services.Invalidate()
	} else if button.Clicked() {
		s.state.Head = false
		if button.ClickModifiers()&w.gitLogMod() != 0 {
			s.state.Refs = toggleGitLogValue(s.state.Refs, it.ref())
		} else {
			s.state.Refs = []string{it.ref()}
		}
		w.gitLogFilterChanged()
	}
	w.contextMenu(button, func() []menuEntry { return w.branchSubmenuEntries(it) })
}

func (w *Workbench) gitLogMod() ui.Modifiers {
	if w.goos == "darwin" {
		return ui.Super
	}
	return ui.Ctrl
}

func (s *gitLogState) tableCommits() []gitx.LogCommit {
	if s.pinned == nil || slices.ContainsFunc(s.commits, func(cm gitx.LogCommit) bool { return cm.Hash == s.pinned.Hash }) {
		return s.commits
	}
	return append([]gitx.LogCommit{*s.pinned}, s.commits...)
}

func (w *Workbench) gitLogTable(c *ui.Context, p *theme.Palette) {
	s := &w.git.log
	rows := s.tableCommits()
	pinned := len(rows) > len(s.commits)
	if s.exact != nil {
		cm := *s.exact
		branchMenuButton(c.Key("git-log-exact"), p, menuEntry{Icon: icons.Focus, Label: locales.GitLogJump(cm.Short, cm.Subject)}).
			OnClick(func() { w.selectGitLogCommit(cm) })
	}
	w.gitLogTableHeader(c, p)
	if s.err != "" || len(rows) == 0 {
		label, color := s.err, p.Deleted
		if label == "" {
			label, color = locales.GitNoCommits(), p.Text2
			if s.loading {
				label = locales.GitGraphLoading()
			}
		}
		ui.Text(c, label).FontSize(theme.FontUI).TextColor(color).Padding(theme.Space8)
		if len(rows) == 0 {
			return
		}
	}
	at := keyboardRows(&s.list)
	if s.scrollMode != gitLogScrollNone {
		first, last := s.list.Visible()
		target := s.scrollTarget(rows, first, last)
		if s.scrollMode == gitLogScrollCommit && rows[target].Hash == s.scrollHash {
			s.list.Choose(target)
		}
		s.list.ScrollTo(target, ui.Start)
		s.scrollMode, s.scrollHash = gitLogScrollNone, ""
	}
	if pinned && s.selected.Has(rows[0].Hash) && s.selected.Len() > 1 {
		if *at == 0 {
			s.selected.Clear()
			s.selected.Add(rows[0].Hash)
		} else {
			s.selected.Remove(rows[0].Hash)
		}
	}
	if *at >= 0 && *at < len(rows) && s.selected.Has(rows[*at].Hash) {
		w.loadGitLogDetail(rows[*at].Hash)
	} else {
		for _, cm := range rows {
			if s.selected.Has(cm.Hash) {
				w.loadGitLogDetail(cm.Hash)
				break
			}
		}
		if s.selected.Len() == 0 && s.detailHash != "" {
			s.detailGeneration++
			s.detailHash, s.detailError, s.detail = "", "", gitx.CommitDetail{}
		}
	}
	s.list.EndReached = func(_ int) { w.loadGitLog(false, false) }
	s.list.NearEnd = 3
	listTheme(c, p).Children(func() {
		list := ui.List(c.Key("git-log-table"), &s.list, len(rows)).Bind(&s.table).Grow(1).MinHeight(0).
			Label(locales.GitLogTitle()).ItemKey(func(i int) any { return rows[i].Hash }).Selection(&s.selected).
			TrackScroll(&s.scroll).Padding(0, theme.ScrollbarGutter, 0, 0)
		if s.focusTable {
			s.table.Focus(c)
			s.focusTable = false
		}
		w.gitScopedKeys(c, &s.table, "gitLogTableFocus")
		list.OnShortcut(0, ui.KeyEnter, w.openFirstGitLogFile)
		list.Rows(func(row ui.ListRow) { w.gitLogCommitRow(row, p, rows[row.Index], pinned) })
	})
}

func (w *Workbench) gitLogTableHeader(c *ui.Context, p *theme.Palette) {
	s := &w.git.log
	ui.Row(c.Key("git-log-columns")).Height(theme.GitRowHeight).Shrink(0).Gap(theme.Space6).
		Padding(0, theme.ScrollbarGutter, 0, theme.Space6).Background(p.Chrome).Children(func() {
		ui.Row(c).Width(s.graphWidth).Shrink(0).Children(func() {
			ui.Icon(c, icons.Branch).FontSize(theme.IconSmall).TextColor(p.Text2).Label(locales.GitGroupGraph())
		})
		gitLogSubjectColumn(gitLogCell(c, p.Text2, locales.GitLogSubject(), 0))
		gitLogCell(c, p.Text2, locales.GitLogAuthor(), theme.GitLogAuthorWidth)
		gitLogCell(c, p.Text2, locales.GitLogDate(), theme.GitLogDateWidth)
		gitLogCell(c, p.Text2, locales.GitLogHash(), theme.GitLogHashWidth)
		if gitLogCanFollow(s.state.Paths) && s.state.Follow || historyFolder(s.state) != "" {
			gitLogCell(c, p.Text2, locales.GitLogPath(), theme.GitLogPathWidth)
		}
	})
}

func gitLogCell(c *ui.Context, color ui.Color, label string, width float32) ui.Element {
	t := ui.Text(c, label).FontSize(theme.FontCaption).TextColor(color).SingleLine().MinWidth(0)
	if width == 0 {
		return t.Grow(1)
	}
	return t.Width(width).Shrink(1)
}

func (w *Workbench) gitLogCommitRow(row ui.ListRow, p *theme.Palette, cm gitx.LogCommit, pinned bool) {
	c, s := row.Context, &w.git.log
	bg, color := p.Base, p.Text
	line := ui.Row(c.Key("git-log-commit-"+cm.Hash)).Height(theme.GitGraphRowHeight).Gap(theme.Space6).
		Padding(0, 0, 0, theme.Space6).Radius(theme.RadiusS).Cursor(ui.CursorPointer).
		Tooltip(commitTooltip(cm, time.Now())).Label(cm.Subject)
	switch {
	case row.Selected():
		bg, color = p.Select.Over(bg), p.AccentText
	case row.Hovered():
		bg = p.Hover.Over(bg)
	}
	i := row.Index
	if pinned {
		i--
	}
	line.Children(func() {
		graph := ui.Box(c).Width(s.graphWidth).Height(theme.GitGraphRowHeight).Shrink(0).Clip()
		if i >= 0 && i < len(s.graph) {
			gr := s.graph[i]
			graph.Draw(func(pt *ui.Painter, r ui.Rect) { drawCommitGraph(pt, r, gr, p, bg) })
		}
		w.gitLogSubject(c, p, color, cm)
		gitLogCell(c, color, cm.Author, theme.GitLogAuthorWidth)
		gitLogCell(c, color, relTime(cm.When, time.Now()), theme.GitLogDateWidth).Tooltip(historyDisplayDate(cm.When))
		gitLogCell(c, color, cm.Short, theme.GitLogHashWidth).Font(theme.CodeFont)
		if s.state.Follow && gitLogCanFollow(s.state.Paths) {
			gitLogCell(c, color, cm.Path, theme.GitLogPathWidth)
		} else if folder := historyFolder(s.state); folder != "" {
			gitLogCell(c, color, folder, theme.GitLogPathWidth)
		}
	})
	w.contextMenu(line, func() []menuEntry {
		if !s.selected.Has(cm.Hash) {
			s.selected.Clear()
			s.selected.Add(cm.Hash)
			s.list.Choose(row.Index)
		}
		return w.gitCommitMenu(s.selectedCommits())
	})
}

func gitLogSubjectColumn(e ui.Element) ui.Element {
	const width = theme.GitLogSubjectMinWidth + theme.BadgeDotSize + 2*theme.Space4
	return e.Grow(1).Basis(width).MinWidth(width)
}

func (w *Workbench) gitLogSubject(c *ui.Context, p *theme.Palette, color ui.Color, cm gitx.LogCommit) {
	gitLogSubjectColumn(ui.Row(c)).Gap(theme.Space4).Clip().Children(func() {
		if pushed, known := w.git.log.pushed[cm.Hash]; known && !pushed {
			ui.Box(c).Size(theme.BadgeDotSize, theme.BadgeDotSize).Radius(theme.RadiusFull).Background(p.Accent).
				Shrink(0).Label(locales.GitLogUnpushed()).Tooltip(locales.GitLogUnpushed())
		}
		// The subject keeps its content width and shrinks before the badges
		// only down to a readable minimum; badges then shrink to theirs.
		label := ui.Text(c, cm.Subject).FontSize(theme.FontCaption).TextColor(color).SingleLine().
			MinWidth(min(theme.GitLogSubjectMinWidth, gitLogTextWidth(c, cm.Subject))).Shrink(1)
		if cm.IsHead {
			label.FontWeight(theme.WeightBold)
		}
		gitLogRefBadges(c, p, cm.Refs)
	})
}

func gitLogTextWidth(c *ui.Context, text string) float32 {
	w, _ := c.MeasureText(0, ui.Span{Text: text, Size: theme.FontCaption})
	return w
}

func (w *Workbench) selectGitLogCommit(cm gitx.LogCommit) {
	s := &w.git.log
	index := slices.IndexFunc(s.commits, func(v gitx.LogCommit) bool { return v.Hash == cm.Hash })
	if index < 0 {
		s.pinned, index = &cm, 0
	} else {
		s.pinned = nil
	}
	s.selected.Clear()
	s.selected.Add(cm.Hash)
	keyboardRows(&s.list)
	s.list.Choose(index)
	s.scrollMode, s.scrollHash = gitLogScrollCommit, cm.Hash
	s.focusTable = true
	w.loadGitLogDetail(cm.Hash)
}
