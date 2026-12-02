package app

import (
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/fileicons"
	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func (g *gitState) rebuildChangeRows() {
	previous := g.changesRows[0]
	for i, files := range [3][]gitx.FileStatus{g.conflictFiles, g.trackedFiles, g.untrackedFiles} {
		g.changesRows[i] = gitChangeRows(files, g.changesTree, g.changesCollapsed)
	}
	firstFile := func(row gitChangeRow) bool { return !row.directory() }
	current := g.changesRows[0]
	first := slices.IndexFunc(current, firstFile)
	if first >= gitConflictViewportRows {
		old := slices.IndexFunc(previous, firstFile)
		if first != old || previous[old].path != current[first].path {
			g.conflictList.ScrollIntoView(first)
		}
	}
}

func (w *Workbench) gitChangesFocused(c *ui.Context) bool {
	if w.view != viewGit || !w.leftOpen {
		return false
	}
	g := &w.git
	return g.conflictList.Handle.FocusWithin(c) || g.trackedList.Handle.FocusWithin(c) || g.untrackedList.Handle.FocusWithin(c)
}

func (g *gitState) visibleChangePaths() []string {
	var paths []string
	collapsed := [3]bool{g.conflictCollapsed, g.trackedCollapsed, g.untrackedCollapsed}
	for i, rows := range g.changesRows {
		if !collapsed[i] {
			for _, row := range rows {
				if !row.directory() {
					paths = append(paths, row.path)
				}
			}
		}
	}
	return paths
}

func (w *Workbench) gitFileList(c *ui.Context, p *theme.Palette, rows []gitChangeRow, list *ui.ListState, label string) {
	listTheme(c, p).Children(func() {
		el := ui.List(c, list, len(rows)).ItemKey(func(i int) any { return rows[i].path }).
			Focusable().Grow(1).MinHeight(0).Padding(0, theme.ScrollbarGutter, theme.Space4, theme.Space6).Label(label)
		for _, key := range w.keyIdx.gitChanges {
			if el.Shortcut(key.mods, key.key) {
				w.pressGitChanges(key.km)
			}
		}
		for _, mods := range []ui.Modifiers{0, ui.Shift} {
			el.OnShortcut(mods, ui.KeyUp, func() { w.moveGitChange(c, -1, mods == ui.Shift) })
			el.OnShortcut(mods, ui.KeyDown, func() { w.moveGitChange(c, 1, mods == ui.Shift) })
		}
		el.Rows(func(row ui.ListRow) {
			w.gitFileRow(row, p, rows[row.Index], list)
		})
	})
}

func (w *Workbench) moveGitChange(c *ui.Context, step int, extend bool) {
	g := &w.git
	paths := g.visibleChangePaths()
	if len(paths) == 0 {
		return
	}
	i := slices.Index(paths, g.changesSelection.cursor)
	if i < 0 && step < 0 {
		i = len(paths)
	}
	i = max(0, min(len(paths)-1, i+step))
	g.changesSelection.choose(paths, i, false, extend)
	lists := [3]*ui.ListState{&g.conflictList, &g.trackedList, &g.untrackedList}
	for j, rows := range g.changesRows {
		at := slices.IndexFunc(rows, func(row gitChangeRow) bool { return !row.directory() && row.path == paths[i] })
		if at >= 0 {
			lists[j].ScrollIntoView(at)
			lists[j].Handle.Focus(c)
			break
		}
	}
}

type gitChangeClick struct {
	mods   ui.Modifiers
	opened bool
}

func (w *Workbench) gitFileRow(row ui.ListRow, p *theme.Palette, change gitChangeRow, list *ui.ListState) {
	c := row.Context
	g := &w.git
	selected := g.changesSelection.paths[change.path] && !change.directory()
	e := ui.ButtonBase(c).Row().Justify(ui.Start).Height(theme.GitRowHeight).Padding(0, theme.Space6, 0, theme.Space10).Gap(theme.Space6).
		Radius(theme.RadiusS).FontSize(theme.FontUI).Cursor(ui.CursorPointer).Label(change.name).Selected(selected)
	if !change.directory() && change.file.Submodule {
		if tags := submoduleStateTags(change.file.SubmoduleState); len(tags) > 0 {
			e.Description(strings.Join(tags, ", "))
		}
	}
	if row.Hovered() || row.Pressed() {
		e.Background(p.Hover)
	}
	if selected {
		e.Background(p.Select)
	}
	e.Children(func() {
		if change.depth > 0 {
			ui.Box(c).Width(float32(change.depth) * theme.TreeIndent).Shrink(0)
		}
		if change.directory() {
			w.gitChangeDirectory(c, p, change)
		} else {
			w.gitChangeFile(c, p, change, selected)
		}
	})
	w.contextMenu(e, func() []menuEntry { return w.changeRowMenu(change) })
	click := ui.Local(e, "git-change-click", func() gitChangeClick { return gitChangeClick{} })
	e.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
			click.mods, click.opened = ev.Mods, false
		}
	})
	if e.DoubleClicked() && !change.directory() && click.mods == 0 {
		click.opened = true
		switch {
		case change.file.Conflict:
			w.openMergeConflict(change.file.Path)
		case change.file.Submodule:
			w.openSubmoduleRepo(change.file)
		default:
			w.pinGitFileDiff(change.file)
			w.openGitChangeFile(change.file)
		}
	}
	if e.Clicked() {
		if !click.opened {
			list.Handle.Focus(c)
			w.clickGitChange(change, e.ClickModifiers())
		}
		click.opened = false
	}
}

func (w *Workbench) clickGitChange(change gitChangeRow, mods ui.Modifiers) {
	g := &w.git
	if change.directory() {
		if g.changesCollapsed == nil {
			g.changesCollapsed = make(map[string]bool)
		}
		g.changesCollapsed[change.path] = !g.changesCollapsed[change.path]
		g.rebuildChangeRows()
		return
	}
	paths := g.visibleChangePaths()
	i := slices.Index(paths, change.path)
	if i < 0 {
		return
	}
	mod := ui.Ctrl
	if w.goos == "darwin" {
		mod = ui.Super
	}
	toggle, extend := mods&mod != 0, mods&ui.Shift != 0
	g.changesSelection.choose(paths, i, toggle, extend)
	if !toggle && !extend {
		switch {
		case change.file.Conflict:
			w.openMergeConflict(change.file.Path)
		case !change.file.Submodule:
			w.openGitFileDiff(change.file)
		}
	}
}

func (w *Workbench) gitChangeDirectory(c *ui.Context, p *theme.Palette, row gitChangeRow) {
	g := &w.git
	chevron := icons.ChevronDown
	collapsed := g.changesCollapsed[row.path]
	if collapsed {
		chevron = icons.ChevronRight
	}
	ui.Icon(c, chevron).FontSize(theme.TreeChevron).TextColor(p.Text3).Shrink(0)
	state := gitDirectoryCheck(row.files)
	pending := g.busy || !gitCapabilities(row.files).stage && !gitCapabilities(row.files).unstage
	w.gitStageBox(c, p, row.name, state, pending, func() {
		w.stageChanges(row.files, state == ui.CheckOn)
	})
	ui.Image(c, fileicons.Lookup(row.name, true, !collapsed)).Size(theme.FileIconSize, theme.FileIconSize).Shrink(0)
	ui.Text(c, row.name).TextColor(p.Text2).SingleLine().MinWidth(0).Shrink(1)
	ui.Spacer(c)
	ui.Text(c, strconv.Itoa(len(row.files))).FontSize(theme.FontCaption).TextColor(p.Text3).Shrink(0).
		Label(locales.GitChanges(len(row.files)))
}

func (w *Workbench) gitChangeFile(c *ui.Context, p *theme.Palette, row gitChangeRow, selected bool) {
	f := row.file
	g := &w.git
	mark := markOf(f)
	if f.Conflict {
		ui.Icon(c, icons.Warning).FontSize(theme.IconSize).TextColor(p.Warning).Label(conflictKindLabel(f.ConflictKind))
	} else {
		w.gitStageBox(c, p, row.name, checkOf(f), g.busy || g.pending[f.Path], func() { w.toggleStage(f) })
	}
	icon := fileicons.Lookup(row.name, false, false)
	if f.Submodule {
		icon = fileicons.Lookup("git", true, false)
	}
	ui.Image(c, icon).Size(theme.FileIconSize, theme.FileIconSize).Shrink(0)
	color, secondary := markColor(p, mark.kind), p.Text3
	if selected {
		color, secondary = p.AccentText, p.AccentText
	}
	title := ui.Text(c, row.name).TextColor(color).SingleLine().MinWidth(0).Shrink(1).MaxWidth(theme.TabTitleMax)
	if !gitChangeHasWorktree(f) {
		title.Strikethrough()
	}
	if f.Submodule {
		submoduleTags(c, p, submoduleStateTags(f.SubmoduleState), selected)
	}
	if dir := path.Dir(f.Path); !g.changesTree && dir != "." {
		ui.Text(c, dir).FontSize(theme.FontCaption).TextColor(secondary).SingleLine().MinWidth(0).Shrink(1)
	}
	ui.Spacer(c)
	if f.Conflict {
		label := conflictKindLabel(f.ConflictKind)
		ui.Text(c, label).FontSize(theme.FontCaption).TextColor(secondary).SingleLine().MinWidth(0).Tooltip(label)
		return
	}
	if count, ok := g.changesCounts[f.Path]; ok {
		ui.Text(c, fmt.Sprintf("+%d −%d", count.added, count.deleted)).FontSize(theme.FontCaption).TextColor(secondary).SingleLine().Shrink(0)
	}
	ui.Text(c, mark.letter).Font(theme.CodeFont).FontSize(theme.FontLetter).TextColor(color).
		Width(theme.GitLetterWidth).TextAlign(ui.Center).Shrink(0).Label(markName(mark)).Tooltip(markName(mark))
}

func (w *Workbench) gitStageBox(c *ui.Context, p *theme.Palette, name string, state ui.CheckState, disabled bool, toggle func()) {
	value := state
	label := locales.GitStageFile(name)
	b := ui.CheckboxStateBase(c.Key("stage"), &value).Size(theme.CheckSize, theme.CheckSize).Shrink(0).Center().
		Radius(theme.RadiusCheck).Border(theme.CheckBorder, p.Text3).Label(label).Tooltip(label)
	setButtonDisabled(b, disabled)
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
	b.OnClick(toggle)
}

func (w *Workbench) openGitFileDiff(f gitx.FileStatus) {
	w.openDiff(changeDiffMode(f), w.git.absPath(f.Path), -1)
}

func changeDiffMode(f gitx.FileStatus) diffMode {
	if checkOf(f) == ui.CheckOn {
		return diffStaged
	}
	return diffWorking
}

func (w *Workbench) pinGitFileDiff(f gitx.FileStatus) {
	file := w.git.absPath(f.Path)
	if t := w.tabForInGroup(diffPath(diffWorking, file), w.activeGroup); t != nil {
		t.preview = false
	}
}

func (w *Workbench) openGitChangeFile(f gitx.FileStatus) {
	if f.Conflict || gitChangeHasWorktree(f) {
		w.openFile(w.git.absPath(f.Path), false)
	}
}
