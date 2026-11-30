package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// titleBar is the window's title bar, under the window controls: the
// project and branch switchers, and the omnibar's entry in the middle.
func (w *Workbench) titleBar(c *ui.Context, p *theme.Palette) {
	bar := c.TitleBar()
	start := theme.Space14
	if bar.Left > 0 {
		start = bar.Left + theme.Space6
	}
	end := theme.Space10 + bar.Right
	ui.Row(c).Height(theme.TitleBarHeight).Shrink(0).Padding(0, end, 0, start).Gap(theme.Space2).
		Background(p.Chrome).BorderWidth(0, 0, theme.Hairline, 0).BorderColor(p.Line).
		DragWindow().Children(func() {
		switcher(c.Key("project"), p, icons.Project, locales.TitleSwitchProject(), func() {
			ui.Text(c, placeholderProject).FontWeight(theme.WeightSemibold)
		})
		ui.Text(c, "/").TextColor(p.Text3).Margin(0, theme.Space1)
		switcher(c.Key("branch"), p, icons.Branch, locales.TitleSwitchBranch(), func() {
			ui.Text(c, placeholderBranch)
			ui.Text(c, "*").FontSize(theme.FontCaption).TextColor(p.Text3).Label(locales.TitleUncommitted())
		})
		ui.Row(c).Grow(1).MinWidth(0).Justify(ui.Center).Padding(0, theme.Space12).Children(func() {
			omnibar(c.Key("omnibar"), p)
		})
		ui.Box(c).Width(theme.TitleBarEndWidth).Shrink(1)
	})
}

// switcher is a title bar button showing what it switches, which opens its
// picker.
func switcher(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, content func()) {
	b := ui.ButtonBase(c).Height(theme.SwitcherHeight).Padding(0, theme.Space8).Gap(theme.Space5).
		Radius(theme.RadiusS).Label(label).Tooltip(label)
	if b.Hovered() || b.Pressed() {
		b.Background(p.Hover)
	}
	b.FontSize(theme.FontUI).TextColor(p.Text).Children(func() {
		ui.Icon(c, icon).FontSize(theme.SwitcherIcon).TextColor(p.Text3)
		content()
		ui.Icon(c, icons.ChevronDown).FontSize(theme.SwitcherIcon).TextColor(p.Text3)
	})
}

// omnibar is the entry of the omnibar, which opens it (F2-1).
func omnibar(c *ui.Context, p *theme.Palette) {
	b := ui.ButtonBase(c).Size(theme.OmniWidth, theme.OmniHeight).MinWidth(0).Shrink(1).
		Padding(0, theme.Space5, 0, theme.Space10).Gap(theme.Space8).Radius(theme.RadiusM).
		Background(p.Base).Border(theme.Hairline, p.Line).Label(locales.OmnibarPlaceholder()).
		KeyShortcuts(keyGoToFile.Mods, keyGoToFile.Key)
	if b.Hovered() {
		b.Background(p.Hover.Over(p.Base))
	}
	b.FontSize(theme.FontUI).TextColor(p.Text3).Children(func() {
		ui.Icon(c, icons.Search)
		ui.Text(c, locales.OmnibarPlaceholder()).Grow(1).MinWidth(0).SingleLine()
		kbd(c, p, keyGoToFile.String())
	})
}

// kbd is a key cap showing a shortcut.
func kbd(c *ui.Context, p *theme.Palette, keys string) {
	ui.Row(c).Padding(0, theme.Space5).Radius(theme.RadiusS).Background(p.Chrome).
		Border(theme.Hairline, p.Line).BorderWidth(theme.Hairline, theme.Hairline, theme.KbdBottomWidth, theme.Hairline).
		Children(func() {
			ui.Text(c, keys).Font(theme.CodeFont).FontSize(theme.FontKbd).TextColor(p.Text2).SingleLine()
		})
}
