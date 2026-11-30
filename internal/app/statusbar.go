package app

import (
	"strconv"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/keymap"
	"github.com/Licoy/huncrow/internal/lsp"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// statusBar shows status only: diagnostics at the start, the caret and the
// file's format at the end. It has no panel switches.
func (w *Workbench) statusBar(c *ui.Context, p *theme.Palette) {
	ui.Row(c).Height(theme.StatusBarHeight).Shrink(0).Padding(0, theme.Space5).Gap(theme.Space1).
		Background(p.Chrome).BorderWidth(theme.Hairline, 0, 0, 0).BorderColor(p.Line).
		FontSize(theme.FontCaption).TextColor(p.Text2).Role(ui.RoleStatus).Children(func() {
		diag := statusButton(c.Key("status-diagnostics"), p,
			locales.StatusErrors(w.problems.errors)+", "+locales.StatusWarnings(w.problems.warnings),
			locales.PanelProblems(), func() {
				ui.Icon(c, icons.Error).FontSize(theme.IconSmall).TextColor(p.Deleted)
				ui.Text(c, strconv.Itoa(w.problems.errors))
				warnIcon := ui.Icon(c, icons.Warning).FontSize(theme.IconSmall).Margin(0, 0, 0, theme.Space4)
				if w.problems.warnings > 0 {
					warnIcon.TextColor(p.Warning)
				}
				ui.Text(c, strconv.Itoa(w.problems.warnings))
			})
		diag.OnClick(func() { w.bottomOpen, w.section = true, sectionProblems })
		w.statusLSPItem(c, p)
		if len(w.pending) > 0 && !w.chordExpired() {
			statusItem(c.Key("status-chord"), p, "", func() {
				ui.Text(c, locales.StatusChordPending(keymap.Format(w.pending, w.goos))).TextColor(p.Text)
			})
		}
		ui.Spacer(c)
		t := w.activeTab()
		if t == nil || t.kind != kindText || t.st == nil {
			return
		}
		pos := t.st.CursorPos()
		line := t.st.Buffer.Line(pos.Line)
		col := utf8.RuneCountInString(line[:min(pos.Col, len(line))]) + 1
		size, style := w.indentOf(t)
		indent := locales.StatusIndentSpaces(size)
		if style == editor.IndentTabs {
			indent = locales.StatusIndent(size)
		}
		eol := locales.StatusEOLLF()
		if t.eol == document.CRLF {
			eol = locales.StatusEOLCRLF()
		}
		lang := locales.StatusPlainText()
		if l := t.st.Buffer.Language(); l != nil {
			lang = l.Name
		}
		for _, s := range []struct{ key, text string }{
			{"status-cursor", locales.StatusCursor(pos.Line+1, col)},
			{"status-indent", indent},
			{"status-encoding", encodingName(t.enc)},
			{"status-eol", eol},
			{"status-language", lang},
		} {
			statusItem(c.Key(s.key), p, "", func() { ui.Text(c, s.text) })
		}
	})
}

// encodingName names an encoding in the status bar.
func encodingName(e document.Encoding) string {
	names := map[document.Encoding]string{
		document.UTF8BOM: "utf8bom", document.UTF16LE: "utf16le", document.UTF16BE: "utf16be",
		document.GBK: "gbk", document.GB18030: "gb18030", document.Big5: "big5",
		document.ShiftJIS: "shiftjis", document.Latin1: "latin1",
	}
	key, ok := names[e]
	if !ok {
		key = "utf8"
	}
	return locales.StatusEncoding(key)
}

// statusLSPItem renders the active file's language server status in the status bar.
func (w *Workbench) statusLSPItem(c *ui.Context, p *theme.Palette) {
	st, ok := w.activeLSPStatus()
	if !ok {
		return
	}
	tip := locales.StatusLSPTooltip(st.Name)
	ver := shortLSPVersion(st.Version)
	switch st.State {
	case lsp.Starting:
		label := locales.StatusLSPStarting(st.Name)
		if st.Restarts > 0 {
			label = locales.StatusLSPRestarting(st.Name, st.Restarts)
		}
		btn := statusButton(c.Key("status-lsp"), p, label, tip, func() {
			ui.Spinner(c).FontSize(theme.IconSmall).TextColor(p.Text2).Label(label)
			ui.Text(c, label).TextColor(p.Text2)
		})
		w.popupMenu(c, p, btn, popupMenuOptions{
			ID:           "status-lsp",
			At:           ui.AnchorTopStart,
			Self:         ui.AnchorBottomStart,
			MarginBottom: theme.Space4,
		}, func() []menuEntry { return w.lspStatusMenuEntries(st, ver) })
	case lsp.Ready:
		label := st.Name
		if ver != "" {
			label = locales.StatusLSPReadyVersion(st.Name, ver)
		}
		btn := statusButton(c.Key("status-lsp"), p, label, tip, func() {
			ui.Icon(c, icons.LSPReady).FontSize(theme.IconSmall).TextColor(p.Added)
			ui.Text(c, label)
		})
		w.popupMenu(c, p, btn, popupMenuOptions{
			ID:           "status-lsp",
			At:           ui.AnchorTopStart,
			Self:         ui.AnchorBottomStart,
			MarginBottom: theme.Space4,
		}, func() []menuEntry { return w.lspStatusMenuEntries(st, ver) })
	case lsp.Crashed:
		label := locales.StatusLSPCrashed(st.Name)
		btn := statusButton(c.Key("status-lsp"), p, label, tip, func() {
			ui.Icon(c, icons.Warning).FontSize(theme.IconSmall).TextColor(p.Deleted)
			ui.Text(c, label).TextColor(p.Deleted)
		})
		btn.OnClick(func() { w.restartLSPServer(st.Name) })
	case lsp.Missing:
		label := locales.StatusLSPMissing(st.Name)
		btn := statusButton(c.Key("status-lsp"), p, label, tip, func() {
			ui.Icon(c, icons.Info).FontSize(theme.IconSmall).TextColor(p.Text3)
			ui.Text(c, label).TextColor(p.Text3)
		})
		btn.OnClick(func() { w.openLSPInstallDialog(st) })
	}
}

func (w *Workbench) lspStatusMenuEntries(st lsp.ServerStatus, ver string) []menuEntry {
	var entries []menuEntry
	if ver != "" {
		entries = append(entries,
			menuEntry{Icon: icons.Info, Label: locales.LspStatusVersion(ver), Disabled: true},
			menuEntry{Sep: true},
		)
	}
	name := st.Name
	entries = append(entries,
		menuEntry{
			Icon:  icons.Refresh,
			Label: locales.ActionRestartLSP(),
			Do:    func() { w.restartLSPServer(name) },
		},
		menuEntry{
			Icon:  icons.OpenFile,
			Label: locales.ActionOpenLSPOutput(),
			Do:    w.openLSPOutput,
		},
	)
	return entries
}

// statusButton is a clickable entry of the status bar.
func statusButton(c *ui.Context, p *theme.Palette, label, tooltip string, content func()) ui.Element {
	e := ui.ButtonBase(c).Height(theme.StatusItemH).Padding(0, theme.Space7).Gap(theme.Space4).Radius(theme.RadiusS).
		Label(label).Tooltip(tooltip)
	if e.Hovered() || e.Pressed() {
		e.Background(p.Hover).TextColor(p.Text)
	}
	e.Children(func() {
		content()
	})
	return e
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
