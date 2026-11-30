package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// Placeholders of the status bar until the editor and LSP land (M1, M5).
const (
	placeholderErrors   = 0
	placeholderWarnings = 0
	placeholderLine     = 1
	placeholderColumn   = 1
	placeholderTabSize  = 4
)

// statusBar shows status only: diagnostics at the start, the caret and the
// file's format at the end. It has no panel switches.
func (w *Workbench) statusBar(c *ui.Context, p *theme.Palette) {
	ui.Row(c).Height(theme.StatusBarHeight).Shrink(0).Padding(0, theme.Space5).Gap(theme.Space1).
		Background(p.Chrome).BorderWidth(theme.Hairline, 0, 0, 0).BorderColor(p.Line).
		FontSize(theme.FontCaption).TextColor(p.Text2).Role(ui.RoleStatus).Children(func() {
		statusItem(c.Key("status-diagnostics"), p,
			locales.StatusErrors(placeholderErrors)+", "+locales.StatusWarnings(placeholderWarnings), func() {
				ui.Icon(c, icons.Error).FontSize(theme.IconSmall).TextColor(p.Deleted)
				ui.Text(c, strconv.Itoa(placeholderErrors))
				ui.Icon(c, icons.Warning).FontSize(theme.IconSmall).Margin(0, 0, 0, theme.Space4)
				ui.Text(c, strconv.Itoa(placeholderWarnings))
			})
		ui.Spacer(c)
		for _, s := range []struct{ key, text string }{
			{"status-cursor", locales.StatusCursor(placeholderLine, placeholderColumn)},
			{"status-indent", locales.StatusIndent(placeholderTabSize)},
			{"status-encoding", locales.StatusEncodingUTF8()},
			{"status-eol", locales.StatusEOLLF()},
			{"status-language", locales.StatusPlainText()},
		} {
			statusItem(c.Key(s.key), p, "", func() { ui.Text(c, s.text) })
		}
	})
}

// statusItem is an entry of the status bar; label names it for assistive
// technology when its text does not.
func statusItem(c *ui.Context, p *theme.Palette, label string, content func()) {
	e := ui.Row(c).Height(theme.StatusItemH).Padding(0, theme.Space7).Gap(theme.Space4).Radius(theme.RadiusS)
	if label != "" {
		e.Label(label)
	}
	if e.Hovered() {
		e.Background(p.Hover).TextColor(p.Text)
	}
	e.Children(func() {
		content()
	})
}
