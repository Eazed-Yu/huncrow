package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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

const (
	definitionTimeout      = 10 * time.Second
	definitionPendingDelay = 300 * time.Millisecond
	definitionResultTTL    = 2 * time.Second
)

// defPhase is the lifecycle phase of an inline go-to-definition feedback popover.
type defPhase int

const (
	defIdle defPhase = iota
	defWaiting
	defPending
	defEmpty
	defTimeout
	defError
)

// defState is a UI-independent state machine tracking go-to-definition timing,
// generation, and result feedback.
type defState struct {
	gen        uint64
	phase      defPhase
	startedAt  time.Time
	expireAt   time.Time
	tab        *docTab
	offset     int
	cursorPos  int
	bufVersion uint64
	message    string
	tooltip    string
	// shown is the phase last shown in the editor's hover card.
	shown defPhase
}

func (s *defState) begin(now time.Time, tab *docTab, offset, cursorPos int, bufVersion uint64) uint64 {
	s.gen++
	s.phase = defWaiting
	s.shown = defIdle
	s.startedAt = now
	s.expireAt = time.Time{}
	s.tab = tab
	s.offset = offset
	s.cursorPos = cursorPos
	s.bufVersion = bufVersion
	s.message = ""
	s.tooltip = ""
	return s.gen
}

func (s *defState) showNoServer(now time.Time, tab *docTab, offset, cursorPos int, bufVersion uint64) {
	s.gen++
	s.phase = defEmpty
	s.shown = defIdle
	s.startedAt = time.Time{}
	s.expireAt = now.Add(definitionResultTTL)
	s.tab = tab
	s.offset = offset
	s.cursorPos = cursorPos
	s.bufVersion = bufVersion
	s.message = locales.LspNoDefinition()
	s.tooltip = ""
}

func (s *defState) tick(now time.Time) bool {
	switch {
	case s.phase == defWaiting && !now.Before(s.startedAt.Add(definitionPendingDelay)):
		s.phase = defPending
		s.message = locales.LspDefinitionPending()
		return true
	case s.isResult() && !s.expireAt.IsZero() && !now.Before(s.expireAt):
		s.clear()
		return true
	default:
		return false
	}
}

func (s *defState) nextWakeup(now time.Time) (time.Duration, bool) {
	switch {
	case s.phase == defWaiting:
		return max(0, s.startedAt.Add(definitionPendingDelay).Sub(now)), true
	case s.isResult() && !s.expireAt.IsZero():
		return max(0, s.expireAt.Sub(now)), true
	default:
		return 0, false
	}
}

func (s *defState) finishFound(gen uint64) bool {
	if gen != s.gen {
		return false
	}
	s.clear()
	return true
}

func (s *defState) finishEmpty(gen uint64, now time.Time, serverName string, progress []lsp.Progress) bool {
	if gen != s.gen {
		return false
	}
	s.phase = defEmpty
	s.startedAt = time.Time{}
	s.expireAt = now.Add(definitionResultTTL)
	s.tooltip = ""
	if serverName != "" && len(progress) > 0 {
		if title := singleLineText(progress[len(progress)-1].Title); title != "" {
			s.message = locales.LspNoDefinitionBusy(serverName, title)
			return true
		}
	}
	s.message = locales.LspNoDefinition()
	return true
}

func (s *defState) finishTimeout(gen uint64, now time.Time) bool {
	if gen != s.gen {
		return false
	}
	s.phase = defTimeout
	s.startedAt = time.Time{}
	s.expireAt = now.Add(definitionResultTTL)
	s.message = locales.LspDefinitionTimeout()
	s.tooltip = ""
	return true
}

func (s *defState) finishError(gen uint64, now time.Time, errMsg string) bool {
	if gen != s.gen {
		return false
	}
	s.phase = defError
	s.startedAt = time.Time{}
	s.expireAt = now.Add(definitionResultTTL)
	full := strings.TrimSpace(errMsg)
	s.message = locales.LspDefinitionFailed(singleLineText(full))
	s.tooltip = full
	return true
}

func (s *defState) cancel() {
	s.gen++
	s.clear()
}

func (s *defState) dismissResult() {
	if s.isResult() {
		s.clear()
	}
}

func (s *defState) clear() {
	s.phase = defIdle
	s.shown = defIdle
	s.startedAt = time.Time{}
	s.expireAt = time.Time{}
	s.tab = nil
	s.message = ""
	s.tooltip = ""
}

func (s *defState) inFlight() bool {
	return s.phase == defWaiting || s.phase == defPending
}

func (s *defState) isResult() bool {
	return s.phase == defEmpty || s.phase == defTimeout || s.phase == defError
}

func (s *defState) showPopover() bool {
	return s.phase == defPending || s.isResult()
}

func (s *defState) showStatus() bool {
	return s.phase == defPending
}

func (s *defState) popoverKey() string {
	if s.phase == defPending {
		return "definition-pending"
	}
	return "definition-empty"
}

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
	w.lsp.def.cancel()
	if w.lsp.defCancel != nil {
		w.lsp.defCancel()
		w.lsp.defCancel = nil
	}
}

func (w *Workbench) lspStatusForTab(t *docTab) (lsp.ServerStatus, bool) {
	if !lspEligible(t) {
		return lsp.ServerStatus{}, false
	}
	return selectLSPStatusForLang(w.lsp.statuses, w.lspLanguageForPath(t.path))
}

// goToDefinition requests definition locations at offset in t from lsp.Manager.
func (w *Workbench) goToDefinition(t *docTab, offset int) {
	if !lspEligible(t) {
		return
	}
	w.syncTabDocument(t)
	w.cancelDefinition()
	w.lsp.defPicker.open = false

	now := time.Now()
	cursor := t.st.Cursor()
	bufVer := t.st.Buffer.Version()

	if w.lsp.mgr == nil || !t.lspOpen {
		w.lsp.def.showNoServer(now, t, offset, cursor, bufVer)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), definitionTimeout)
	w.lsp.defCancel = cancel
	gen := w.lsp.def.begin(now, t, offset, cursor, bufVer)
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
		timedOut := errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)
		if !timedOut && (errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled)) {
			return
		}
		if err == nil && !timedOut {
			locs = dedupLocations(locs)
		}

		var targets []defTarget
		if err == nil && !timedOut && len(locs) > 1 {
			targets = buildDefTargets(locs, openTexts, loadOpts, ws)
		}

		w.update(func() {
			if lspGen != w.lsp.gen || gen != w.lsp.def.gen || !w.hasTab(t) {
				return
			}
			w.lsp.defCancel = nil
			doneAt := time.Now()
			if timedOut {
				w.lsp.def.finishTimeout(gen, doneAt)
				return
			}
			if err != nil {
				w.lsp.def.finishError(gen, doneAt, err.Error())
				return
			}
			if len(locs) == 0 {
				var serverName string
				var progress []lsp.Progress
				if st, ok := w.lspStatusForTab(t); ok && st.State == lsp.Ready {
					serverName = st.Name
					progress = st.Progress
				}
				w.lsp.def.finishEmpty(gen, doneAt, serverName, progress)
				return
			}
			if !w.lsp.def.finishFound(gen) {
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

// syncDefinitionFeedback cancels or clears definition feedback when the active
// tab, buffer version, or cursor changes, advances pending/expiry timers,
// shows the feedback as the editor's hover card at the symbol, and schedules
// the next UI wakeup.
func (w *Workbench) syncDefinitionFeedback(c *ui.Context) {
	d := &w.lsp.def
	if d.phase == defIdle {
		return
	}
	t := d.tab
	stale := t == nil ||
		!w.hasTab(t) ||
		w.activeTab() != t ||
		t.st == nil ||
		t.st.Buffer.Version() != d.bufVersion ||
		t.st.Cursor() != d.cursorPos
	if stale {
		if d.inFlight() {
			w.cancelDefinition()
		} else {
			d.clear()
		}
		return
	}
	now := c.Now()
	d.tick(now)
	if d.showPopover() && d.shown != d.phase && t.mdMode != mdModePreview {
		// The editor places its hover card at the text and closes it on
		// pointer presses, scrolling, edits and Escape; renderHover draws
		// the feedback into it while t.hover.def holds.
		d.shown = d.phase
		off := max(0, min(d.offset, t.st.Buffer.Len()))
		pos := t.st.Buffer.Pos(off)
		start, end := identRange(t.st.Buffer.Line(pos.Line), pos.Col)
		t.hover.def = true
		t.st.ShowHover(off-pos.Col+start, off-pos.Col+end, "", nil)
	}
	if wait, ok := d.nextWakeup(now); ok {
		c.After(wait)
	}
}

// identRange returns the byte range of the identifier around col in line, or
// col..col when there is none.
func identRange(line string, col int) (start, end int) {
	col = max(0, min(col, len(line)))
	isIdent := func(r rune) bool { return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	start, end = col, col
	for start > 0 {
		r, n := utf8.DecodeLastRuneInString(line[:start])
		if !isIdent(r) {
			break
		}
		start -= n
	}
	for end < len(line) {
		r, n := utf8.DecodeRuneInString(line[end:])
		if !isIdent(r) {
			break
		}
		end += n
	}
	return start, end
}

// renderDefFeedback draws the go-to-definition pending or result feedback into
// the editor's hover panel, styled as the hover card.
func (w *Workbench) renderDefFeedback(c *ui.Context, p *theme.Palette, panel ui.Element) {
	d := &w.lsp.def
	msg := d.message
	theme.ShadowPopover.On(panel, p).Background(p.Elev).Border(theme.Hairline, p.Line).
		Radius(theme.RadiusL).Padding(theme.Space6, theme.Space10).MaxWidth(theme.DefFeedbackMaxWidth).
		Margin(0, 0, theme.Space4, 0).Role(ui.RoleStatus).Label(msg)
	if d.tooltip != "" {
		panel.Tooltip(d.tooltip)
	}
	phase := d.phase
	panel.Children(func() {
		ui.Row(c.Key(d.popoverKey())).Gap(theme.Space6).AlignItems(ui.Center).Children(func() {
			switch phase {
			case defPending:
				ui.Spinner(c).FontSize(theme.IconSmall).TextColor(p.Text2).Label(msg)
				ui.Text(c, msg).FontSize(theme.FontSmall).TextColor(p.Text).SingleLine()
			case defError:
				ui.Text(c, msg).FontSize(theme.FontSmall).TextColor(p.Deleted).SingleLine()
			default:
				ui.Text(c, msg).FontSize(theme.FontSmall).TextColor(p.Text2).SingleLine()
			}
		})
	})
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
