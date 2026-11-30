package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// rail is the narrow bar of icons at the window's start: the left panel's
// views at the top, the terminal and settings at the bottom.
func (w *Workbench) rail(c *ui.Context, p *theme.Palette) {
	ui.Column(c).Width(theme.RailWidth).Shrink(0).AlignItems(ui.Center).Gap(theme.RailGap).Padding(theme.Space6, 0).
		Background(p.Chrome).BorderWidth(0, theme.Hairline, 0, 0).BorderColor(p.Line).
		Role(ui.RoleToolbar).Children(func() {
		for _, v := range []struct {
			view   leftView
			key    string
			icon   *ui.SVG
			label  string
			action string
		}{
			{viewFiles, "rail-files", icons.Files, locales.ViewFiles(), "view.files"},
			{viewSearch, "rail-search", icons.Search, locales.ViewSearch(), "view.search"},
			{viewGit, "rail-git", icons.Git, locales.ViewGit(), "view.git"},
		} {
			b := IconButton{
				Icon: v.icon, Label: v.label, Keys: w.shortcut(v.action), Size: Regular, Quiet: true,
				On: w.leftOpen && w.view == v.view,
			}
			if v.view == viewGit {
				b.Badge = strconv.Itoa(placeholderGitChanges)
				b.Description = locales.GitChanges(placeholderGitChanges)
			}
			b.Build(c.Key(v.key)).OnClick(func() { w.pickView(v.view) })
		}
		ui.Spacer(c)
		IconButton{
			Icon: icons.Terminal, Label: locales.PanelTerminal(), Keys: w.shortcut("terminal.toggle"),
			Size: Regular, Quiet: true, On: w.bottomOpen,
		}.Build(c.Key("rail-terminal")).OnClick(func() { w.bottomOpen = !w.bottomOpen })
		IconButton{
			Icon: icons.Settings, Label: locales.RailSettings(), Keys: w.shortcut("settings.open"), Size: Regular, Quiet: true,
		}.Build(c.Key("rail-settings")).PopoverMenuButton(w.settingsMenu, ui.PopoverMenuButtonOptions{
			At: ui.AnchorTopEnd, Self: ui.AnchorBottomStart,
		})
	})
}

// settingsMenu is the menu of the settings button until the settings page
// lands (F2-1): the appearance.
func (w *Workbench) settingsMenu(m *ui.Menu) {
	open := m.Item(locales.ActionOpenSettings()).Disabled(w.opts.UserData == "")
	if s := w.shortcut("settings.open"); s.Single {
		open.Shortcut(s.Mods, s.Key)
	}
	if open.Chosen() {
		w.openSettings()
	}
	m.Separator()
	m.Submenu(locales.MenuAppearance(), func(m *ui.Menu) {
		for _, it := range []struct {
			mode  theme.Mode
			label string
		}{
			{theme.ModeSystem, locales.ThemeSystem()},
			{theme.ModeLight, locales.ThemeLight()},
			{theme.ModeDark, locales.ThemeDark()},
		} {
			if m.Item(it.label).Radio(w.mode == it.mode).Chosen() {
				w.setMode(it.mode)
			}
		}
	})
}
