package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// leftPanel is the left panel, width wide: a head with the view's title
// and actions, and the view.
func (w *Workbench) leftPanel(c *ui.Context, p *theme.Palette, width float32) {
	ui.Column(c).Width(width).Shrink(0).MinHeight(0).AlignItems(ui.Stretch).Background(p.Base).
		Role(ui.RoleComplementary).Children(func() {
		ui.Row(c).Height(theme.DockHeadHeight).Shrink(0).Padding(0, theme.Space8, 0, theme.Space10).Gap(theme.Space4).
			Children(func() {
				ui.Text(c, w.viewTitle()).FontSize(theme.FontBody).FontWeight(theme.WeightSemibold).
					TextColor(p.Text).Padding(0, 0, 0, theme.Space4).SingleLine()
				ui.Spacer(c)
				ui.Row(c).Children(func() { w.viewActions(c) })
			})
		switch w.view {
		case viewFiles:
			emptyState(c, p, icons.FolderOpen, locales.FilesEmptyTitle(), locales.FilesEmptyHint())
		case viewSearch:
			emptyState(c, p, icons.Search, locales.SearchEmptyTitle(), locales.SearchEmptyHint())
		case viewGit:
			emptyState(c, p, icons.Git, locales.GitEmptyTitle(), locales.GitEmptyHint())
		}
	})
}

func (w *Workbench) viewTitle() string {
	switch w.view {
	case viewSearch:
		return locales.ViewSearch()
	case viewGit:
		return locales.ViewGit()
	}
	return locales.ViewFiles()
}

// viewActions are the buttons of the left panel's head, for its view. They
// do nothing until the views land (M1–M3).
func (w *Workbench) viewActions(c *ui.Context) {
	type action struct {
		key   string
		icon  *ui.SVG
		label string
	}
	var actions []action
	switch w.view {
	case viewFiles:
		actions = []action{
			{"files-new-file", icons.NewFile, locales.ActionNewFile()},
			{"files-new-folder", icons.NewFolder, locales.ActionNewFolder()},
			{"files-collapse", icons.CollapseAll, locales.ActionCollapseAll()},
		}
	case viewSearch:
		actions = []action{
			{"search-refresh", icons.Refresh, locales.ActionRefresh()},
			{"search-clear", icons.Clear, locales.ActionClearResults()},
		}
	case viewGit:
		actions = []action{
			{"git-refresh", icons.Refresh, locales.ActionRefresh()},
			{"git-more", icons.More, locales.ActionMore()},
		}
	}
	for _, a := range actions {
		IconButton{Icon: a.icon, Label: a.label}.Build(c.Key(a.key))
	}
}

// emptyState fills the rest of a panel with what it shows once it has
// content.
func emptyState(c *ui.Context, p *theme.Palette, icon *ui.SVG, title, hint string) {
	ui.Column(c).Grow(1).MinHeight(0).Center().Gap(theme.Space6).Padding(theme.Space24).Children(func() {
		ui.Icon(c, icon).FontSize(theme.EmptyIconSize).TextColor(p.Text3).Margin(0, 0, theme.Space4, 0)
		ui.Text(c, title).FontSize(theme.FontBody).FontWeight(theme.WeightSemibold).TextColor(p.Text2).TextAlign(ui.Center)
		ui.Text(c, hint).FontSize(theme.FontSmall).TextColor(p.Text3).TextAlign(ui.Center)
	})
}

// center is the editor area: the tab bar, the path bar, the editor and the
// bottom panel under them.
func (w *Workbench) center(c *ui.Context, p *theme.Palette) {
	ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Background(p.Base).Role(ui.RoleMain).
		Children(func() {
			w.tabBar(c, p)
			w.pathBar(c, p)
			w.welcome(c, p)
			if w.bottomOpen {
				_, height := c.Size()
				split := Splitter{
					Value: &w.bottomHeight, Min: theme.BottomPanelMin,
					Max: max(theme.BottomPanelMin, height-theme.TitleBarHeight-theme.StatusBarHeight-
						theme.TabBarHeight-theme.PathBarHeight-theme.BottomPanelEditorMin),
					Reset: theme.BottomPanelHeight, Across: true, Reverse: true, Label: locales.ResizeBottomPanel(),
				}
				split.Build(c.Key("split-bottom"))
				w.bottomPanel(c, p, split.Size())
			}
		})
}

// tabBar is the editor's capsule tabs, after the back and forward buttons.
func (w *Workbench) tabBar(c *ui.Context, p *theme.Palette) {
	ui.Row(c).Height(theme.TabBarHeight).Shrink(0).Padding(0, theme.Space8, 0, theme.Space6).Gap(theme.Space4).
		Background(p.Chrome).BorderWidth(0, 0, theme.Hairline, 0).BorderColor(p.Line).Children(func() {
		IconButton{Icon: icons.ArrowLeft, Label: locales.ActionGoBack()}.Build(c.Key("nav-back"))
		IconButton{Icon: icons.ArrowRight, Label: locales.ActionGoForward()}.Build(c.Key("nav-forward"))
		separator(c, p)
		tab(c.Key("tab-welcome"), p, icons.Brand, locales.TabWelcome(), true)
		ui.Spacer(c)
		IconButton{Icon: icons.SplitEditor, Label: locales.ActionSplitEditor()}.Build(c.Key("split-editor"))
		IconButton{Icon: icons.More, Label: locales.ActionMore()}.Build(c.Key("editor-more"))
	})
}

// tab is a capsule tab.
func tab(c *ui.Context, p *theme.Palette, icon *ui.SVG, title string, on bool) {
	t := ui.ButtonBase(c).Height(theme.TabHeight).Padding(0, theme.Space10).Gap(theme.Space6).
		Radius(theme.RadiusM).Border(theme.Hairline, ui.Transparent).Role(ui.RoleTab).Label(title)
	color, iconColor := p.Text2, p.Text3
	switch {
	case on:
		theme.ShadowTab.On(t.Background(p.Base).BorderColor(p.Line), p)
		color, iconColor = p.Text, p.AccentText
	case t.Hovered():
		t.Background(p.Hover)
	}
	t.Children(func() {
		ui.Icon(c, icon).FontSize(theme.TabIconSize).TextColor(iconColor)
		ui.Text(c, title).FontSize(theme.FontUI).TextColor(color).SingleLine()
	})
}

// separator is a short upright hairline between groups of a bar.
func separator(c *ui.Context, p *theme.Palette) {
	ui.Box(c).Size(theme.Hairline, theme.SeparatorH).Margin(0, theme.Space4).Background(p.Line)
}

// pathBar is the path of the editor's file, with the editor's tools at its
// end.
func (w *Workbench) pathBar(c *ui.Context, p *theme.Palette) {
	ui.Row(c).Height(theme.PathBarHeight).Shrink(0).Padding(0, theme.Space8, 0, theme.Space14).Gap(theme.Space3).
		BorderWidth(0, 0, theme.Hairline, 0).BorderColor(p.Line).FontSize(theme.FontSmall).TextColor(p.Text3).
		Children(func() {
			ui.Text(c, placeholderProject).TextColor(p.Text2).SingleLine()
			ui.Icon(c, icons.ChevronRight)
			ui.Text(c, locales.TabWelcome()).TextColor(p.Text).SingleLine()
			ui.Spacer(c)
			IconButton{Icon: icons.Search, Label: locales.ActionFind()}.Build(c.Key("editor-find"))
			IconButton{Icon: icons.WordWrap, Label: locales.ActionWordWrap()}.Build(c.Key("editor-wrap"))
			IconButton{Icon: icons.Blame, Label: locales.ActionBlame()}.Build(c.Key("editor-blame"))
		})
}

// welcome fills the editor while no file is open: the app, and the
// shortcuts worth knowing first.
func (w *Workbench) welcome(c *ui.Context, p *theme.Palette) {
	ui.Column(c).Grow(1).MinHeight(0).Center().Gap(theme.Space8).Padding(theme.Space24).Clip().Children(func() {
		ui.Icon(c, icons.Brand).FontSize(theme.WelcomeIconSize).TextColor(p.Accent)
		ui.Text(c, locales.AppName()).FontSize(theme.FontHero).FontWeight(theme.WeightSemibold).TextColor(p.Text)
		ui.Text(c, locales.WelcomeTagline()).FontSize(theme.FontBody).TextColor(p.Text2).TextAlign(ui.Center)
		ui.Column(c).Gap(theme.Space8).Margin(theme.Space16, 0, 0, 0).AlignItems(ui.Stretch).Children(func() {
			for _, s := range []struct {
				label string
				keys  Shortcut
			}{
				{locales.ActionGoToFile(), keyGoToFile},
				{locales.ActionToggleLeftPanel(), keyToggleLeftPanel},
				{locales.ActionToggleBottomPanel(), keyToggleBottomPanel},
				{locales.ActionToggleTerminal(), keyToggleTerminal},
			} {
				ui.Row(c).Gap(theme.Space24).Children(func() {
					ui.Text(c, s.label).FontSize(theme.FontUI).TextColor(p.Text2).Grow(1).SingleLine()
					kbd(c, p, s.keys.String())
				})
			}
		})
	})
}

// bottomPanel is the bottom panel, height high: Terminal, Problems and
// Output.
func (w *Workbench) bottomPanel(c *ui.Context, p *theme.Palette, height float32) {
	ui.Column(c).Height(height).Shrink(0).AlignItems(ui.Stretch).Background(p.Base).Role(ui.RoleRegion).
		Label(locales.PanelSections()).Children(func() {
		ui.Row(c).Height(theme.PanelHeadHeight).Shrink(0).Padding(0, theme.Space8, 0, theme.Space10).Gap(theme.Space8).
			Children(func() {
				Pills(c.Key("panel-sections"), locales.PanelSections(), &w.section, []Pill{
					{Text: locales.PanelTerminal()},
					{Text: locales.PanelProblems()},
					{Text: locales.PanelOutput()},
				})
				ui.Spacer(c)
				ui.Row(c).Children(func() {
					IconButton{Icon: icons.Maximize, Label: locales.ActionMaximizePanel()}.Build(c.Key("panel-maximize"))
					IconButton{Icon: icons.Close, Label: locales.ActionClosePanel(), Keys: keyToggleBottomPanel}.
						Build(c.Key("panel-close")).OnClick(func() { w.bottomOpen = false })
				})
			})
		msg := locales.TerminalEmpty()
		switch w.section {
		case sectionProblems:
			msg = locales.ProblemsEmpty()
		case sectionOutput:
			msg = locales.OutputEmpty()
		}
		ui.Column(c).Grow(1).MinHeight(0).Padding(theme.Space4, theme.Space16).Clip().Children(func() {
			ui.Text(c, msg).Font(theme.CodeFont).FontSize(theme.FontUI).TextColor(p.Text3)
		})
	})
}
