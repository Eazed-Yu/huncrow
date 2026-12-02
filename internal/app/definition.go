package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/fileicons"
	"github.com/Licoy/huncrow/internal/fsutil"
	"github.com/Licoy/huncrow/internal/lsp"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/internal/workspace"
	"github.com/Licoy/huncrow/locales"
)

const definitionTimeout = 3 * time.Second

// defTarget is one candidate location shown in the multi-definition picker.
type defTarget struct {
	loc     lsp.Location
	line    int // 1-based line number
	preview string
}

// defPicker holds state for the multi-definition selection popover.
type defPicker struct {
	open  bool
	items []defTarget
	sel   int
	list  ui.ListState
}

func (w *Workbench) cancelDefinition() {
	w.lsp.defGen++
	if w.lsp.defCancel != nil {
		w.lsp.defCancel()
		w.lsp.defCancel = nil
	}
}

// goToDefinition requests definition locations at offset in t from lsp.Manager.
func (w *Workbench) goToDefinition(t *docTab, offset int) {
	if !lspEligible(t) {
		return
	}
	w.syncTabDocument(t)
	w.cancelDefinition()
	w.lsp.defPicker.open = false

	if w.lsp.mgr == nil || !t.lspOpen {
		w.toast(locales.LspNoDefinition())
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), definitionTimeout)
	w.lsp.defCancel = cancel
	gen := w.lsp.defGen
	lspGen := w.lsp.gen
	mgr := w.lsp.mgr
	path := t.path
	loadOpts := document.LoadOptions{Fallback: w.fallbackEncoding()}
	ws := w.ws

	// Capture snapshots of open buffers so preview extraction uses unsaved
	// text without touching UI state from the background goroutine.
	openTexts := make(map[string]string, len(w.tabs))
	for _, tab := range w.tabs {
		if lspEligible(tab) && tab.access == workspaceDocument {
			openTexts[filepath.Clean(tab.path)] = tab.st.Buffer.String()
		}
	}

	go func() {
		defer cancel()
		locs, err := mgr.Definition(ctx, path, offset)
		if ctx.Err() != nil {
			return
		}
		locs = dedupLocations(locs)

		var targets []defTarget
		if err == nil && len(locs) > 1 {
			targets = buildDefTargets(locs, openTexts, loadOpts, ws)
		}

		w.update(func() {
			if lspGen != w.lsp.gen || gen != w.lsp.defGen || !w.hasTab(t) {
				return
			}
			if err != nil || len(locs) == 0 {
				w.toast(locales.LspNoDefinition())
				return
			}
			if len(locs) == 1 {
				w.jumpToLocation(locs[0])
				return
			}
			w.lsp.defPicker.open = true
			w.lsp.defPicker.items = targets
			w.lsp.defPicker.sel = 0
			w.lsp.defPicker.list.ScrollIntoView(0)
		})
	}()
}

// dedupLocations removes duplicate definition locations while preserving order.
func dedupLocations(locs []lsp.Location) []lsp.Location {
	if len(locs) <= 1 {
		return locs
	}
	out := make([]lsp.Location, 0, len(locs))
	for _, loc := range locs {
		dup := false
		for _, prev := range out {
			if fsutil.EqualPath(prev.Path, loc.Path) && prev.Range == loc.Range {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, loc)
		}
	}
	return out
}

func buildDefTargets(locs []lsp.Location, openTexts map[string]string, opts document.LoadOptions, ws *workspace.Workspace) []defTarget {
	cache := make(map[string]string, len(locs))
	textFor := func(p string) string {
		clean := filepath.Clean(p)
		if s, ok := openTexts[clean]; ok {
			return s
		}
		if s, ok := cache[clean]; ok {
			return s
		}
		doc, err := (document.File{Path: p, Workspace: ws}).Load(opts)
		if err != nil || doc == nil || doc.Kind != document.Text {
			cache[clean] = ""
			return ""
		}
		cache[clean] = doc.Text
		return doc.Text
	}

	targets := make([]defTarget, 0, len(locs))
	for _, loc := range locs {
		line, preview := lineAndPreviewAtOffset(textFor(loc.Path), loc.Range.Start)
		targets = append(targets, defTarget{
			loc:     loc,
			line:    line,
			preview: preview,
		})
	}
	return targets
}

// lineAndPreviewAtOffset returns the 1-based line number and trimmed line text
// for byte offset in text.
func lineAndPreviewAtOffset(text string, offset int) (int, string) {
	if text == "" {
		return 1, ""
	}
	off := max(0, min(offset, len(text)))
	line := strings.Count(text[:off], "\n") + 1
	start := strings.LastIndexByte(text[:off], '\n') + 1
	end := strings.IndexByte(text[off:], '\n')
	if end < 0 {
		end = len(text)
	} else {
		end += off
	}
	return line, strings.TrimSpace(text[start:end])
}

// jumpToLocation navigates to loc, pushing the current cursor location onto
// navigation history and selecting the target range when non-empty.
func (w *Workbench) jumpToLocation(loc lsp.Location) {
	if loc.Path == "" {
		return
	}
	w.lsp.defPicker.open = false
	w.nav.Visit(w.place())
	t := w.openFile(loc.Path, false)
	if t == nil {
		return
	}
	r := loc.Range
	if t.st != nil && t.kind == kindText {
		applyByteRange(t.st, r)
		return
	}
	t.goRange = &r
}

// applyByteRange scrolls st to r.Start and selects [r.Start, r.End] when non-empty.
func applyByteRange(st *editor.State, r lsp.Range) {
	n := st.Buffer.Len()
	start := max(0, min(r.Start, n))
	end := max(start, min(r.End, n))
	st.GoTo(st.Buffer.Pos(start))
	if end > start {
		st.Select(start, end)
	}
}

// defPickerView renders the anchored multi-definition chooser popover when
// Definition returns more than one location.
func (w *Workbench) defPickerView(c *ui.Context, p *theme.Palette, anchor ui.Element) {
	dp := &w.lsp.defPicker
	if !dp.open || len(dp.items) == 0 {
		return
	}
	if dp.sel < 0 || dp.sel >= len(dp.items) {
		dp.sel = 0
	}
	title := locales.LspDefinitionsTitle(len(dp.items))

	ui.Overlay(c, func() {
		panel := ui.Column(c.Key("lsp-def-picker")).
			AttachTo(anchor, ui.AnchorTop, ui.AnchorTop).
			Margin(theme.Space12, 0, 0, 0).
			Width(theme.DefPickerWidth).AlignItems(ui.Stretch).
			Background(p.Elev).Border(theme.Hairline, p.Line).Radius(theme.RadiusL).Clip().
			Role(ui.RoleDialog).Label(title)
		theme.ShadowPopover.On(panel, p)

		panel.Children(func() {
			ui.Row(c).Padding(theme.Space8, theme.Space12).Children(func() {
				ui.Text(c, title).FontSize(theme.FontSmall).FontWeight(theme.WeightSemibold).TextColor(p.Text2)
			})
			ui.Box(c).Height(theme.Hairline).Background(p.Line)

			items := dp.items
			dp.list.Label = func(i int) string {
				if i < 0 || i >= len(items) {
					return ""
				}
				return fmt.Sprintf("%s:%d", w.relPath(items[i].loc.Path), items[i].line)
			}
			ui.List(c.Key("lsp-def-list"), &dp.list, len(items)).MaxHeight(theme.DefPickerListMax).
				Padding(theme.Space4, theme.ScrollbarGutter, theme.Space4, theme.Space4).
				Label(title).AutoFocus().Rows(func(row ui.ListRow) {
				i := row.Index
				it := items[i]
				rc := row.Context
				rel := w.relPath(it.loc.Path)
				name := filepath.Base(it.loc.Path)

				b := ui.ButtonBase(rc).Justify(ui.Start).Height(theme.DefPickerRowHeight).Padding(0, theme.Space8).
					Gap(theme.Space8).Radius(theme.RadiusS).AlignItems(ui.Center).Cursor(ui.CursorPointer).
					Label(fmt.Sprintf("%s:%d", rel, it.line)).Selected(i == dp.sel).Background(ui.Transparent)
				if row.Hovered() || b.Hovered() {
					b.Background(p.Hover)
				}
				color := p.Text
				if i == dp.sel {
					b.Background(p.Select)
					color = p.AccentText
				}
				b.Children(func() {
					ui.Image(rc, fileicons.Lookup(name, false, false)).Size(theme.TabIconSize, theme.TabIconSize).Shrink(0)
					ui.Text(rc, fmt.Sprintf("%s:%d", rel, it.line)).FontSize(theme.FontSmall).
						TextColor(color).SingleLine().Shrink(0)
					if it.preview != "" {
						ui.Text(rc, it.preview).Font(theme.CodeFont).FontSize(theme.FontCaption).
							TextColor(p.Text3).SingleLine().Grow(1).MinWidth(0)
					}
				})
				if b.Clicked() {
					w.jumpToLocation(it.loc)
				}
			})
		})

		switch {
		case panel.PressedOutside() || panel.OverlayShortcut(0, ui.KeyEscape):
			dp.open = false
		case panel.OverlayShortcut(0, ui.KeyDown):
			dp.sel = (dp.sel + 1) % len(dp.items)
			dp.list.ScrollIntoView(dp.sel)
		case panel.OverlayShortcut(0, ui.KeyUp):
			dp.sel = (dp.sel - 1 + len(dp.items)) % len(dp.items)
			dp.list.ScrollIntoView(dp.sel)
		case panel.OverlayShortcut(0, ui.KeyEnter):
			if dp.sel >= 0 && dp.sel < len(dp.items) {
				w.jumpToLocation(dp.items[dp.sel].loc)
			}
		}
	})
}
