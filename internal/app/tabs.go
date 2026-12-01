package app

import (
	"path"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	mygomd "github.com/egoist/mygo/ui/markdown"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/fileicons"
	"github.com/Licoy/huncrow/internal/fsutil"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/lsp"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// tabKind is what a tab shows of its file.
type tabKind int

const (
	kindLoading tabKind = iota
	kindText
	kindImage
	kindBinary
	kindTooLarge
	kindFailed
	// kindSettings is the settings page's tab, of no file.
	kindSettings
	// kindDiff is a diff of a file, whose path diffPath makes.
	kindDiff
)

// tabInfo is a note on how a text file opened, which the info banner
// shows.
type tabInfo int

const (
	infoNone tabInfo = iota
	// infoLongLine: a line too long to lay out, read-only in plain text.
	infoLongLine
	// infoLarge: read-only and without highlighting for its size.
	infoLarge
	// infoNoHighlight: without highlighting for its size.
	infoNoHighlight
	// infoReadOnly: a file the user cannot write.
	infoReadOnly
)

// docTab is a tab of the editor: a file and what shows it.
type docTab struct {
	id   int
	path string
	// preview is the tab a single click opens, which the next one
	// replaces, until it is edited or double-clicked.
	preview      bool
	kind         tabKind
	err          string
	st           *editor.State
	editorHandle ui.Handle
	editorBounds ui.Rect
	img          ui.ImageSource
	// imgW and imgH are the image's size in pixels, 0 when unknown.
	imgW, imgH int
	info       tabInfo

	// The file as loaded or last saved.
	enc    document.Encoding
	eol    document.EOL
	indent document.Indent
	stamp  document.Stamp
	size   int64

	// savedEnc and savedEOL record the metadata last read from or written to
	// disk; metaDirty and metaVer track pending metadata-only changes (e.g. EOL).
	savedEnc  document.Encoding
	savedEOL  document.EOL
	metaDirty bool
	metaVer   uint64

	// Status-bar manual overrides for indentation and syntax language.
	indentOverride bool
	langOverride   bool
	customLang     *editor.Language

	// Per-tab native Markdown preview state.
	mdMode             markdownMode
	mdOpts             *mygomd.Options
	mdDir              string
	mdScroll           ui.ScrollState
	mdLastEditorScroll float64
	mdSyncInit         bool

	// loadGen is the generation of the load under way or last done.
	loadGen uint64
	// saving tells a save is under way; recheck that the file changed on
	// disk meanwhile.
	saving, recheck bool
	// deleted tells the file is gone from disk; conflict that it changed
	// there while edited, which the banner asks about; force that the
	// user keeps their version, which the next save writes over the disk's.
	deleted, conflict, force bool
	// goTo is where the caret goes once the file is loaded.
	goTo *editor.Pos
	// goLen is how many bytes after goTo get selected, as a match of the
	// search opens.
	goLen int
	// goRange selects a byte range once the file finishes loading (e.g. LSP definition).
	goRange *lsp.Range
	// goScroll is the vertical scroll position restored from a session, applied
	// after the editor's first layout frame when hasScroll is true.
	goScroll  float32
	hasScroll bool
	// baseGen is the generation of the read of the gutter's base, the
	// file's version in HEAD.
	baseGen uint64
	// diff is what a diff tab compares.
	diff *diffDoc

	// LSP document sync, word indexing, diagnostic backgrounds, and request state.
	lspOpen    bool
	lspLang    string
	lspVer     uint64
	lspText    string
	diagVer    int
	diagBgVer  uint64
	diagBgDark bool
	wordsReady bool
	wordsVer   uint64
	comp       completionTabState
	hover      hoverTabState
}

func (t *docTab) dirty() bool { return (t.st != nil && t.st.Buffer.Modified()) || t.metaDirty }

func (t *docTab) name() string {
	switch t.kind {
	case kindSettings:
		return locales.SettingsTitle()
	case kindDiff:
		return diffName(t.diff.mode, t.diff.file)
	}
	return filepath.Base(t.path)
}

// file is the file t shows, or compares; "" for none.
func (t *docTab) file() string {
	switch t.kind {
	case kindSettings:
		return ""
	case kindDiff:
		return t.diff.file
	}
	return t.path
}

func (w *Workbench) tab(id int) *docTab {
	for _, t := range w.tabs {
		if t.id == id {
			return t
		}
	}
	return nil
}

func (w *Workbench) hasTab(t *docTab) bool { return slices.Contains(w.tabs, t) }

func (w *Workbench) activeTab() *docTab { return w.tab(w.active) }

func (w *Workbench) tabFor(path string) *docTab {
	for _, t := range w.tabs {
		if t.path == path {
			return t
		}
	}
	return nil
}

func (w *Workbench) tabForPath(path string) *docTab {
	if path == "" {
		return nil
	}
	for _, t := range w.tabs {
		if t.path != "" && fsutil.EqualPath(t.path, path) {
			return t
		}
	}
	return nil
}

func (w *Workbench) tabIDs() []int {
	ids := make([]int, len(w.tabs))
	for i, t := range w.tabs {
		ids[i] = t.id
	}
	return ids
}

func (w *Workbench) dirtyTabs() []*docTab {
	var dirty []*docTab
	for _, t := range w.tabs {
		if t.dirty() {
			dirty = append(dirty, t)
		}
	}
	return dirty
}

// place is where the editor is: the active tab's file and caret.
func (w *Workbench) place() navEntry {
	t := w.activeTab()
	if t == nil {
		return navEntry{}
	}
	if t.kind == kindDiff {
		return navEntry{}
	}
	e := navEntry{Path: t.path}
	if t.st != nil {
		pos := t.st.CursorPos()
		e.Line, e.Col = pos.Line, pos.Col
	}
	return e
}

// openFile shows path in a tab: the tab showing it already, else the
// preview tab in its place, or a new tab after the active one.
func (w *Workbench) openFile(path string, preview bool) {
	w.bottomMax = false
	w.noteRecent(path)
	if t := w.tabFor(path); t != nil {
		if !preview {
			t.preview = false
		}
		w.activate(t.id, true)
		return
	}
	w.nav.Visit(w.place())
	if preview {
		for _, t := range w.tabs {
			if t.preview && !t.dirty() && !t.saving {
				w.lspCloseTab(t)
				*t = docTab{id: t.id, path: path, preview: true}
				w.active = t.id
				w.load(t, false)
				return
			}
		}
	}
	t := &docTab{id: w.nextID, path: path, preview: preview}
	w.nextID++
	at := len(w.tabs)
	if i := slices.Index(w.tabIDs(), w.active); i >= 0 {
		at = i + 1
	}
	w.tabs = slices.Insert(w.tabs, at, t)
	w.active = t.id
	w.load(t, false)
}

// activate makes tab id the active one; record notes the place left in
// the history.
func (w *Workbench) activate(id int, record bool) {
	w.bottomMax = false
	if id == w.active {
		return
	}
	if record {
		w.nav.Visit(w.place())
	}
	w.active = id
}

// goBack and goForward go to the places of the history.
func (w *Workbench) goBack() {
	if e, ok := w.nav.Back(w.place()); ok {
		w.goPlace(e)
	}
}

func (w *Workbench) goForward() {
	if e, ok := w.nav.Forward(w.place()); ok {
		w.goPlace(e)
	}
}

// goPlace shows a place of the history, opening its file again when its
// tab closed.
func (w *Workbench) goPlace(e navEntry) {
	if e.Path == settingsPagePath {
		w.openSettingsPage()
		return
	}
	pos := editor.Pos{Line: e.Line, Col: e.Col}
	t := w.tabFor(e.Path)
	if t == nil {
		t = &docTab{id: w.nextID, path: e.Path, goTo: &pos}
		w.nextID++
		w.tabs = append(w.tabs, t)
		w.active = t.id
		w.load(t, false)
		return
	}
	w.active = t.id
	if t.st != nil {
		t.st.GoTo(pos)
	} else {
		t.goTo = &pos
	}
}

// closeTabs closes the tabs of ids, asking first about their unsaved
// changes.
func (w *Workbench) closeTabs(ids []int) { w.askClose(ids, nil) }

func (w *Workbench) closeActive() {
	if w.active != 0 {
		w.closeTabs([]int{w.active})
	}
}

// dropTabs closes the tabs of ids, unsaved changes and all; the tab beside
// the active one becomes active when it closes.
func (w *Workbench) dropTabs(ids []int) {
	at := slices.Index(w.tabIDs(), w.active)
	for _, t := range w.tabs {
		if slices.Contains(ids, t.id) {
			w.lspCloseTab(t)
		}
	}
	w.tabs = slices.DeleteFunc(w.tabs, func(t *docTab) bool { return slices.Contains(ids, t.id) })
	if w.tab(w.active) != nil {
		return
	}
	w.active = 0
	if len(w.tabs) > 0 {
		w.active = w.tabs[min(max(at, 0), len(w.tabs)-1)].id
	}
}

// clampTabScrollX clamps x within the horizontal scroll range [0, maxX].
func clampTabScrollX(x, maxX float32) float32 {
	if maxX <= 0 {
		return 0
	}
	return min(max(x, 0), maxX)
}

// tabBar is the editor's capsule tabs, after the back and forward buttons.
// When workbench.tabsWrap is enabled it wraps onto multiple rows; otherwise it
// scrolls horizontally with mouse wheel and trackpad support plus an overflow
// dropdown listing all open tabs.
func (w *Workbench) tabBar(c *ui.Context, p *theme.Palette) {
	if w.active != w.tabLastActive {
		w.tabLastActive = w.active
		if w.active != 0 {
			w.tabRevealID = w.active
		}
	}
	wrap := w.set.WorkbenchTabsWrap
	bar := ui.Row(c).Shrink(0).Gap(theme.Space4).
		Background(p.Chrome).BorderWidth(0, 0, theme.Hairline, 0).BorderColor(p.Line)
	if wrap {
		bar.MinHeight(theme.TabBarHeight).AlignItems(ui.Start).
			Padding(theme.TabBarPadY, theme.Space8, theme.TabBarPadY, theme.Space6)
	} else {
		bar.Height(theme.TabBarHeight).
			Padding(0, theme.Space8, 0, theme.Space6)
	}
	bar.Children(func() {
		ui.Row(c).Height(theme.TabHeight).Shrink(0).Gap(theme.Space4).Children(func() {
			IconButton{Icon: icons.ArrowLeft, Label: locales.ActionGoBack(), Keys: w.shortcut("nav.back"),
				Disabled: !w.nav.CanBack()}.Build(c.Key("nav-back")).OnClick(w.goBack)
			IconButton{Icon: icons.ArrowRight, Label: locales.ActionGoForward(), Keys: w.shortcut("nav.forward"),
				Disabled: !w.nav.CanForward()}.Build(c.Key("nav-forward")).OnClick(w.goForward)
			separator(c, p)
		})
		if wrap {
			ui.Row(c.Key("tabs-wrap")).Grow(1).MinWidth(0).Wrap().Gap(theme.Space4).Role(ui.RoleTabList).Children(func() {
				if len(w.tabs) == 0 {
					welcomeTab(c.Key("tab-welcome"), p)
				}
				for _, t := range w.tabs {
					w.tabButton(c.Key("tab-"+strconv.Itoa(t.id)), p, t)
				}
			})
		} else {
			tabsScroll := ui.ScrollHorizontal(c.Key("tabs-scroll")).TrackScroll(&w.tabScroll).
				Scrollbars(false).Grow(1).MinWidth(0).Height(theme.TabBarHeight).
				AlignItems(ui.Center).Gap(theme.Space4).Role(ui.RoleTabList)
			tabsScroll.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputScroll && ev.DX == 0 && ev.DY != 0 && w.tabScroll.MaxX > 0 {
					w.tabScroll.X = clampTabScrollX(w.tabScroll.X+ev.DY, w.tabScroll.MaxX)
					return true
				}
				return false
			})
			tabsScroll.Children(func() {
				if len(w.tabs) == 0 {
					welcomeTab(c.Key("tab-welcome"), p)
				}
				for _, t := range w.tabs {
					w.tabButton(c.Key("tab-"+strconv.Itoa(t.id)), p, t)
				}
			})
		}
		ui.Row(c).Height(theme.TabHeight).Shrink(0).Gap(theme.Space4).Children(func() {
			if !wrap && w.tabScroll.MaxX > 1 {
				overflowBtn := IconButton{
					Icon:  icons.ChevronDown,
					Label: locales.ActionOpenTabs(),
					Badge: strconv.Itoa(len(w.tabs)),
				}.Build(c.Key("tabs-overflow"))
				w.popupMenu(c, p, overflowBtn, popupMenuOptions{
					ID:        "tabs-overflow",
					At:        ui.AnchorBottomEnd,
					Self:      ui.AnchorTopEnd,
					MarginTop: theme.Space4,
					MinWidth:  theme.TabOverflowMenuWidth,
					MaxWidth:  theme.MenuMaxWidth,
					MaxHeight: theme.TabOverflowMaxHeight,
					OnClose:   func() { w.tabOverflowSearch = "" },
				}, w.tabOverflowMenuEntries)
			}
			IconButton{Icon: icons.SplitEditor, Label: locales.ActionSplitEditor(), Keys: w.shortcut("editor.split"),
				Disabled: true}.Build(c.Key("split-editor"))
			moreBtn := IconButton{Icon: icons.More, Label: locales.ActionMore()}.Build(c.Key("editor-more"))
			w.popupMenu(c, p, moreBtn, popupMenuOptions{
				ID:        "tabs-more",
				At:        ui.AnchorBottomEnd,
				Self:      ui.AnchorTopEnd,
				MarginTop: theme.Space4,
			}, w.tabsMenuEntries)
		})
	})
	w.tabRevealID = 0
}

// tabOverflowMenuEntries builds the searchable dropdown menu listing all open tabs.
func (w *Workbench) tabOverflowMenuEntries() []menuEntry {
	entries := make([]menuEntry, 0, len(w.tabs)+1)
	entries = append(entries, menuEntry{
		Search: &w.tabOverflowSearch,
		Label:  locales.TabsSearchPlaceholder(),
	})
	for _, t := range w.tabs {
		id := t.id
		name := t.name()
		entry := menuEntry{
			Label:   name,
			Checked: id == w.active,
			Do: func() {
				w.activate(id, true)
				w.tabRevealID = id
			},
		}
		switch t.kind {
		case kindSettings:
			entry.Icon = icons.Settings
		case kindDiff:
			entry.Icon = icons.Diff
		default:
			entry.Image = fileicons.Lookup(name, false, false)
		}
		if file := t.file(); file != "" {
			if dir := path.Dir(w.relPath(file)); dir != "." && dir != "/" {
				entry.InlineNote = dir
			}
		}
		if t.dirty() {
			entry.Note = locales.TabUnsaved()
		}
		entries = append(entries, entry)
	}
	return entries
}

// tabsMenuEntries builds the menu of the tab bar's More button.
func (w *Workbench) tabsMenuEntries() []menuEntry {
	otherIDs := tabCloseOtherIDs(w.tabs, w.active)
	savedIDs := tabCloseSavedIDs(w.tabs)
	return []menuEntry{
		{
			Icon:     icons.Close,
			Label:    locales.ActionCloseTab(),
			Shortcut: w.shortcut("tab.close").Text,
			Disabled: w.active == 0,
			Do:       w.closeActive,
		},
		{
			Icon:     icons.Clear,
			Label:    locales.ActionCloseOtherTabs(),
			Disabled: len(otherIDs) == 0,
			Do:       func() { w.closeTabs(otherIDs) },
		},
		{
			Icon:     icons.Check,
			Label:    locales.ActionCloseSavedTabs(),
			Disabled: len(savedIDs) == 0,
			Do:       func() { w.closeTabs(savedIDs) },
		},
		{
			Icon:     icons.Clear,
			Label:    locales.ActionCloseAllTabs(),
			Disabled: len(w.tabs) == 0,
			Do:       func() { w.closeTabs(w.tabIDs()) },
		},
	}
}

// tabCloseOtherIDs returns the IDs of all tabs other than targetID.
func tabCloseOtherIDs(tabs []*docTab, targetID int) []int {
	if targetID == 0 || len(tabs) < 2 {
		return nil
	}
	var ids []int
	for _, t := range tabs {
		if t.id != targetID {
			ids = append(ids, t.id)
		}
	}
	return ids
}

// tabCloseRightIDs returns the IDs of all tabs to the right of targetID.
func tabCloseRightIDs(tabs []*docTab, targetID int) []int {
	found := false
	var ids []int
	for _, t := range tabs {
		if found {
			ids = append(ids, t.id)
			continue
		}
		if t.id == targetID {
			found = true
		}
	}
	return ids
}

// tabCloseSavedIDs returns the IDs of all tabs without unsaved modifications.
func tabCloseSavedIDs(tabs []*docTab) []int {
	var ids []int
	for _, t := range tabs {
		if !t.dirty() {
			ids = append(ids, t.id)
		}
	}
	return ids
}

// tabContextMenuEntries builds the right-click context menu for tab id.
func (w *Workbench) tabContextMenuEntries(id int) []menuEntry {
	t := w.tab(id)
	if t == nil {
		return nil
	}
	otherIDs := tabCloseOtherIDs(w.tabs, id)
	rightIDs := tabCloseRightIDs(w.tabs, id)
	savedIDs := tabCloseSavedIDs(w.tabs)
	var entries []menuEntry
	if isMarkdownTab(t) {
		entries = append(entries,
			menuEntry{
				Icon:    icons.Preview,
				Label:   locales.ActionMarkdownPreview(),
				Checked: t.mdMode == mdModePreview,
				Do: func() {
					if tab := w.tab(id); tab != nil {
						w.activate(id, true)
						w.setMarkdownMode(tab, mdModePreview)
					}
				},
			},
			menuEntry{
				Icon:    icons.SplitEditor,
				Label:   locales.ActionMarkdownSplit(),
				Checked: t.mdMode == mdModeSplit,
				Do: func() {
					if tab := w.tab(id); tab != nil {
						w.activate(id, true)
						w.setMarkdownMode(tab, mdModeSplit)
					}
				},
			},
			menuEntry{
				Icon:    icons.Code,
				Label:   locales.ActionMarkdownEdit(),
				Checked: t.mdMode == mdModeEdit,
				Do: func() {
					if tab := w.tab(id); tab != nil {
						w.activate(id, true)
						w.setMarkdownMode(tab, mdModeEdit)
					}
				},
			},
			menuEntry{Sep: true},
		)
	}
	entries = append(entries,
		menuEntry{
			Icon:     icons.Close,
			Label:    locales.ActionCloseTab(),
			Shortcut: w.shortcut("tab.close").Text,
			Do:       func() { w.closeTabs([]int{id}) },
		},
		menuEntry{
			Icon:     icons.Clear,
			Label:    locales.ActionCloseOtherTabs(),
			Disabled: len(otherIDs) == 0,
			Do:       func() { w.closeTabs(otherIDs) },
		},
		menuEntry{
			Icon:     icons.ArrowRight,
			Label:    locales.ActionCloseTabsToRight(),
			Disabled: len(rightIDs) == 0,
			Do:       func() { w.closeTabs(rightIDs) },
		},
		menuEntry{
			Icon:     icons.Check,
			Label:    locales.ActionCloseSavedTabs(),
			Disabled: len(savedIDs) == 0,
			Do:       func() { w.closeTabs(savedIDs) },
		},
		menuEntry{
			Icon:     icons.Clear,
			Label:    locales.ActionCloseAllTabs(),
			Disabled: len(w.tabs) == 0,
			Do:       func() { w.closeTabs(w.tabIDs()) },
		},
		menuEntry{Sep: true},
		menuEntry{
			Icon:     icons.Pin,
			Label:    locales.ActionKeepOpen(),
			Disabled: !t.preview,
			Do: func() {
				if tab := w.tab(id); tab != nil {
					tab.preview = false
				}
			},
		},
	)
	if file := t.file(); file != "" {
		inWorkspace := w.ws != nil && inside(file, w.ws.Root())
		entries = append(entries,
			menuEntry{Sep: true},
			menuEntry{
				Icon:  icons.Copy,
				Label: locales.ActionCopyPath(),
				Do:    func() { w.services.WriteClipboard(file) },
			},
			menuEntry{
				Icon:  icons.Copy,
				Label: locales.ActionCopyRelativePath(),
				Do:    func() { w.services.WriteClipboard(w.relPath(file)) },
			},
			menuEntry{
				Icon:  icons.FolderOpen,
				Label: w.revealLabel(),
				Do:    func() { mygo.Shell.ShowItemInFolder(file) },
			},
			menuEntry{
				Icon:     icons.Focus,
				Label:    locales.ActionRevealInFiles(),
				Disabled: !inWorkspace,
				Do:       func() { w.revealPath(file) },
			},
		)
	}
	return entries
}

// welcomeTab is the tab of the welcome page, while no file is open.
func welcomeTab(c *ui.Context, p *theme.Palette) {
	t := ui.Row(c).Height(theme.TabHeight).Padding(0, theme.Space10).Gap(theme.Space6).
		Radius(theme.RadiusM).Border(theme.Hairline, p.Line).Background(p.Base).Role(ui.RoleTab).
		Label(locales.TabWelcome())
	theme.ShadowTab.On(t, p)
	t.Children(func() {
		ui.Icon(c, icons.Brand).FontSize(theme.TabIconSize).TextColor(p.AccentText)
		ui.Text(c, locales.TabWelcome()).FontSize(theme.FontUI).TextColor(p.Text).SingleLine()
	})
}

// tabButton is the capsule tab of t: its file's icon and name, italic
// while it previews, struck through once the file is deleted, and the
// dot of unsaved changes, which turns into the close button under the
// pointer.
func (w *Workbench) tabButton(c *ui.Context, p *theme.Palette, t *docTab) {
	on := t.id == w.active
	name := t.name()
	b := ui.ButtonBase(c).Height(theme.TabHeight).MinWidth(theme.TabMinWidth).Shrink(0).
		Padding(0, theme.Space5, 0, theme.Space10).Gap(theme.Space6).Radius(theme.RadiusM).
		Border(theme.Hairline, ui.Transparent).Role(ui.RoleTab).Label(name)
	if !w.set.WorkbenchTabsWrap && w.tabRevealID != 0 && w.tabRevealID == t.id {
		b.ScrollIntoView()
		w.tabRevealID = 0
	}
	switch t.kind {
	case kindSettings:
		b.Tooltip(name)
	case kindDiff:
		b.Tooltip(w.relPath(t.diff.file))
	default:
		b.Tooltip(w.relPath(t.path))
	}
	if on {
		b.Selected(true)
	}
	hovered := b.Hovered()
	color := p.Text2
	switch {
	case on:
		theme.ShadowTab.On(b.Background(p.Base).BorderColor(p.Line), p)
		color = p.Text
	case hovered:
		b.Background(p.Hover)
	}
	b.Children(func() {
		switch t.kind {
		case kindSettings:
			ui.Icon(c, icons.Settings).FontSize(theme.TabIconSize).TextColor(p.Text2).Shrink(0)
		case kindDiff:
			ui.Icon(c, icons.Diff).FontSize(theme.TabIconSize).TextColor(p.Text2).Shrink(0)
		default:
			ui.Image(c, fileicons.Lookup(name, false, false)).Size(theme.TabIconSize, theme.TabIconSize).Shrink(0)
		}
		title := ui.Text(c, name).FontSize(theme.FontUI).TextColor(color).SingleLine().
			MaxWidth(theme.TabTitleMax)
		if t.preview {
			title.Italic()
		}
		if t.deleted {
			title.Strikethrough()
		}
		switch {
		case hovered:
			x := ui.ButtonBase(c.Key("close-"+strconv.Itoa(t.id))).Size(theme.TabCloseSize, theme.TabCloseSize).
				Shrink(0).Center().Radius(theme.RadiusS).Label(locales.ActionCloseTab()).
				Tooltip(w.withKeys(locales.ActionCloseTab(), "tab.close"))
			if x.Hovered() {
				x.Background(p.Hover)
			}
			x.Children(func() { ui.Icon(c, icons.Close).FontSize(theme.IconSmall).TextColor(p.Text2) })
			if x.Clicked() {
				w.closeTabs([]int{t.id})
			}
		case t.dirty():
			ui.Row(c).Size(theme.TabCloseSize, theme.TabCloseSize).Shrink(0).Center().
				Label(locales.TabUnsaved()).Children(func() {
				ui.Box(c).Size(theme.DotSize, theme.DotSize).Radius(theme.RadiusFull).Background(p.Accent)
			})
		default:
			ui.Row(c).Size(theme.TabCloseSize, theme.TabCloseSize).Shrink(0).Center().Children(func() {
				ui.Box(c).Size(theme.DotSize, theme.DotSize).Radius(theme.RadiusFull).Background(p.Text3)
			})
		}
	})
	tabID := t.id
	w.contextMenu(b, func() []menuEntry { return w.tabContextMenuEntries(tabID) })
	if btn, ok := b.PressedButton(); ok && btn == 2 {
		w.closeTabs([]int{t.id})
		return
	}
	if b.DoubleClicked() {
		t.preview = false
	}
	if b.Clicked() {
		w.activate(t.id, true)
	}
}

// withKeys is a tooltip naming a control and the keys of its action.
func (w *Workbench) withKeys(label, action string) string {
	if s := w.shortcut(action); !s.IsZero() {
		return locales.TooltipWithShortcut(label, s.Text)
	}
	return label
}
