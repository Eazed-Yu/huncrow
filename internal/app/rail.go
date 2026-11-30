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
			if n := w.gitChangeCount(); v.view == viewGit && n > 0 {
				b.Badge = badgeCount(n)
				b.Description = locales.GitChanges(n)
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

// settingsMenu is the menu of the settings button: the settings page,
// settings.json, the appearance and the language.
func (w *Workbench) settingsMenu(m *ui.Menu) {
	open := m.Item(locales.ActionOpenSettings())
	if s := w.shortcut("settings.open"); s.Single {
		open.Shortcut(s.Mods, s.Key)
	}
	if open.Chosen() {
		w.openSettingsPage()
	}
	if m.Item(locales.ActionOpenSettingsJSON()).Disabled(w.opts.UserData == "").Chosen() {
		w.openSettings()
	}
	m.Separator()
	m.Submenu(locales.MenuAppearance(), func(m *ui.Menu) {
		for _, mode := range []theme.Mode{theme.ModeSystem, theme.ModeLight, theme.ModeDark} {
			if m.Item(modeName(mode)).Radio(w.mode == mode).Chosen() {
				w.setMode(mode)
			}
		}
	})
	m.Submenu(locales.MenuLanguage(), func(m *ui.Menu) {
		for _, tag := range localeTags {
			if m.Item(localeName(tag)).Radio(w.set.Locale == tag).Chosen() {
				w.setLocaleSetting(tag)
			}
		}
	})
}

// badgeMax is the largest count a badge shows as it is.
const badgeMax = 99

// badgeCount is n as a badge shows it: "99+" past badgeMax.
func badgeCount(n int) string {
	if n > badgeMax {
		return strconv.Itoa(badgeMax) + "+"
	}
	return strconv.Itoa(n)
}
