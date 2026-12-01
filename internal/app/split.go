package app

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/fsutil"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

const (
	splitRatioDefault float32 = 0.5
	splitRatioMin     float32 = 0.2
	splitRatioMax     float32 = 0.8
)

// tabGroupUI holds per-group tab bar UI state for one editor group.
type tabGroupUI struct {
	tabScroll         ui.ScrollState
	tabRevealID       int
	tabLastActive     int
	tabOverflowSearch string
}

// Split-editor localized label accessors.
func splitLabelSplitRight() string     { return locales.ActionSplitRight() }
func splitLabelMoveOtherGroup() string { return locales.ActionMoveToOtherGroup() }
func splitLabelCloseGroup() string     { return locales.ActionCloseGroup() }
func splitLabelResizeEditors() string  { return locales.ResizeSplitEditors() }

// clampSplitRatio normalizes a split ratio into [splitRatioMin, splitRatioMax],
// falling back to splitRatioDefault for non-positive or >= 1 values.
func clampSplitRatio(r float32) float32 {
	if r <= 0 || r >= 1 {
		return splitRatioDefault
	}
	return max(splitRatioMin, min(r, splitRatioMax))
}

// editorSplitSpec describes the pixel metrics for the two-group horizontal split.
type editorSplitSpec struct {
	leftW  float32
	minW   float32
	maxW   float32
	resetW float32
}

// computeEditorSplitLayout converts total center width and splitRatio into pixel
// widths for Splitter clamping and reset.
func computeEditorSplitLayout(availW, ratio float32) editorSplitSpec {
	ratio = clampSplitRatio(ratio)
	if availW <= 0 {
		return editorSplitSpec{}
	}
	minW := availW * splitRatioMin
	maxW := availW * splitRatioMax
	resetW := availW * splitRatioDefault
	leftW := max(minW, min(availW*ratio, maxW))
	return editorSplitSpec{
		leftW:  leftW,
		minW:   minW,
		maxW:   maxW,
		resetW: resetW,
	}
}

// groupTabs returns all tabs belonging to editor group gi in slice order.
func (w *Workbench) groupTabs(gi int) []*docTab {
	var out []*docTab
	for _, t := range w.tabs {
		if t.group == gi {
			out = append(out, t)
		}
	}
	return out
}

// groupTabIDs returns the IDs of all tabs belonging to editor group gi.
func (w *Workbench) groupTabIDs(gi int) []int {
	var ids []int
	for _, t := range w.tabs {
		if t.group == gi {
			ids = append(ids, t.id)
		}
	}
	return ids
}

// tabForInGroup returns the tab showing path in editor group gi, or nil.
func (w *Workbench) tabForInGroup(path string, gi int) *docTab {
	for _, t := range w.tabs {
		if t.group == gi && t.path == path {
			return t
		}
	}
	return nil
}

// tabForPathInGroup returns the tab matching path (via fsutil.EqualPath) in
// editor group gi, or nil.
func (w *Workbench) tabForPathInGroup(path string, gi int) *docTab {
	if path == "" {
		return nil
	}
	for _, t := range w.tabs {
		if t.group == gi && t.path != "" && fsutil.EqualPath(t.path, path) {
			return t
		}
	}
	return nil
}

// activeTabIDIn returns the active tab ID in editor group gi, or 0 for none.
func (w *Workbench) activeTabIDIn(gi int) int {
	if gi < 0 || gi > 1 {
		return 0
	}
	if id := w.groupActive[gi]; id != 0 {
		if t := w.tab(id); t != nil && t.group == gi {
			return id
		}
	}
	if gi == w.activeGroup && w.active != 0 {
		if t := w.tab(w.active); t != nil && t.group == gi {
			return t.id
		}
	}
	return 0
}

// activeTabIn returns the active tab in editor group gi, or nil.
func (w *Workbench) activeTabIn(gi int) *docTab {
	return w.tab(w.activeTabIDIn(gi))
}

// setActiveGroup switches focus to editor group gi and synchronizes w.active.
func (w *Workbench) setActiveGroup(gi int) {
	if gi < 0 || gi > 1 {
		return
	}
	if gi == 1 && !w.splitOpen {
		return
	}
	w.activeGroup = gi
	if id := w.activeTabIDIn(gi); id != 0 {
		w.groupActive[gi] = id
		w.active = id
		return
	}
	if gt := w.groupTabs(gi); len(gt) > 0 {
		w.groupActive[gi] = gt[0].id
		w.active = gt[0].id
		return
	}
	w.groupActive[gi] = 0
	w.active = 0
}

// syncGroupState reconciles groupActive/activeGroup if external code updated
// w.active directly (for example openSettingsPage, openDiff, or tests).
func (w *Workbench) syncGroupState() {
	if t := w.tab(w.active); t != nil {
		if t.group != 0 && t.group != 1 {
			t.group = 0
		}
		if t.group == 1 && !w.splitOpen {
			t.group = 0
		}
		if w.activeGroup != t.group || w.groupActive[t.group] != t.id {
			w.activeGroup = t.group
			w.groupActive[t.group] = t.id
		}
	}
}

// reconcileGroups enforces the split-editor invariants:
//   - Group 1 becoming empty collapses split mode back to Group 0.
//   - Group 0 becoming empty while Group 1 has tabs promotes Group 1 to Group 0
//     and collapses split mode.
//   - Each non-empty group has a valid groupActive[gi].
//   - w.active == w.groupActive[w.activeGroup].
func (w *Workbench) reconcileGroups() {
	for _, t := range w.tabs {
		if t.group != 0 && t.group != 1 {
			t.group = 0
		}
	}
	g0 := w.groupTabs(0)
	g1 := w.groupTabs(1)

	switch {
	case len(g1) == 0:
		w.splitOpen = false
		w.activeGroup = 0
		w.groupActive[1] = 0
		w.tabGroup[1] = tabGroupUI{}
	case len(g0) == 0:
		for _, t := range g1 {
			t.group = 0
		}
		w.groupActive[0] = w.groupActive[1]
		w.groupActive[1] = 0
		w.splitOpen = false
		w.activeGroup = 0
		w.tabGroup[0] = w.tabGroup[1]
		w.tabGroup[1] = tabGroupUI{}
		g0 = g1
		g1 = nil
	default:
		w.splitOpen = true
	}

	groups := [2][]*docTab{g0, g1}
	for gi := range 2 {
		gt := groups[gi]
		if len(gt) == 0 {
			w.groupActive[gi] = 0
			continue
		}
		if t := w.tab(w.groupActive[gi]); t == nil || t.group != gi {
			if gi == w.activeGroup {
				if at := w.tab(w.active); at != nil && at.group == gi {
					w.groupActive[gi] = at.id
					continue
				}
			}
			w.groupActive[gi] = gt[0].id
		}
	}

	if !w.splitOpen || w.activeGroup < 0 || w.activeGroup > 1 {
		w.activeGroup = 0
	}
	w.active = w.groupActive[w.activeGroup]
}

// peerTabs returns all other tabs in w.tabs that represent the same file path
// (or share the same text buffer) as t.
func (w *Workbench) peerTabs(t *docTab) []*docTab {
	if t == nil {
		return nil
	}
	var peers []*docTab
	for _, o := range w.tabs {
		if o == t {
			continue
		}
		sameBuf := t.st != nil && t.st.Buffer != nil && o.st != nil && o.st.Buffer == t.st.Buffer
		samePath := t.path != "" && o.path == t.path
		if sameBuf || samePath {
			peers = append(peers, o)
		}
	}
	return peers
}

// textPeerTab returns an already-loaded text peer tab for t (same path, kindText,
// non-nil editor state), or nil if none exists.
func (w *Workbench) textPeerTab(t *docTab) *docTab {
	if t == nil || t.path == "" {
		return nil
	}
	for _, o := range w.tabs {
		if o != t && o.path == t.path && o.kind == kindText && o.st != nil && o.st.Buffer != nil {
			return o
		}
	}
	return nil
}

// hasSurvivingPeer reports whether another tab outside closingIDs represents
// the same file path as t and is an open text document.
func (w *Workbench) hasSurvivingPeer(t *docTab, closing map[int]bool) bool {
	if t == nil || t.path == "" {
		return false
	}
	for _, o := range w.tabs {
		if o == t || closing[o.id] {
			continue
		}
		if o.path == t.path && o.kind == kindText && o.st != nil {
			return true
		}
	}
	return false
}

// populatePeerTab copies shared buffer and metadata from src into dst, giving
// dst its own independent editor.State (cursor, selection, scroll) while
// live-syncing edits via the shared *editor.Buffer.
func (w *Workbench) populatePeerTab(dst, src *docTab) {
	dst.path = src.path
	dst.enc = src.enc
	dst.eol = src.eol
	dst.indent = src.indent
	dst.stamp = src.stamp
	dst.size = src.size
	dst.savedEnc = src.savedEnc
	dst.savedEOL = src.savedEOL
	dst.metaDirty = src.metaDirty
	dst.metaVer = src.metaVer
	dst.indentOverride = src.indentOverride
	dst.langOverride = src.langOverride
	dst.customLang = src.customLang
	dst.info = src.info
	dst.deleted = src.deleted
	dst.saveErr = src.saveErr
	dst.conflict = src.conflict
	dst.force = src.force
	dst.loadGen = src.loadGen

	switch src.kind {
	case kindText:
		if src.st != nil && src.st.Buffer != nil {
			dst.kind = kindText
			dst.st = &editor.State{
				Buffer:   src.st.Buffer,
				OnInput:  func(ev ui.InputEvent) bool { return w.editorInputFor(dst, ev) },
				Label:    src.name(),
				ReadOnly: src.st.ReadOnly,
			}
			dst.st.GoTo(src.st.CursorPos())
			dst.st.SetScrollY(src.st.ScrollY())
			if src.st.DiffBase != nil {
				w.setBase(dst, src.st.DiffBase)
			}
			w.attachEditorLSP(dst)
			dst.lspOpen = src.lspOpen
			dst.lspLang = src.lspLang
			dst.lspVer = src.lspVer
			dst.lspText = src.lspText
			dst.wordsReady = src.wordsReady
			dst.wordsVer = src.wordsVer
		} else {
			dst.kind = kindLoading
			w.load(dst, false)
		}
	case kindImage:
		dst.kind = kindImage
		dst.img = src.img
		dst.imgW = src.imgW
		dst.imgH = src.imgH
	case kindBinary, kindTooLarge, kindFailed:
		dst.kind = src.kind
		dst.err = src.err
	case kindSettings:
		dst.kind = kindSettings
	case kindDiff:
		dst.kind = kindDiff
		if src.diff != nil {
			dst.diff = &diffDoc{
				mode:        src.diff.mode,
				file:        src.diff.file,
				commitHash:  src.diff.commitHash,
				commitShort: src.diff.commitShort,
				parentHash:  src.diff.parentHash,
				relPath:     src.diff.relPath,
				origPath:    src.diff.origPath,
				fileStatus:  src.diff.fileStatus,
				goLine:      -1,
			}
			w.loadDiff(dst)
		}
	default:
		dst.kind = kindLoading
		w.load(dst, false)
	}
}

// syncPeerAfterSave propagates saved disk stamp, clean metadata, and cleared
// deleted/conflict/force flags to all peer tabs sharing path or buffer with t.
func (w *Workbench) syncPeerAfterSave(t *docTab, path string, enc document.Encoding, eol document.EOL, stamp document.Stamp) {
	for _, peer := range w.peerTabs(t) {
		if peer.path == path {
			peer.stamp = stamp
		}
		peer.deleted = false
		peer.saveErr = nil
		peer.conflict = false
		peer.force = false
		peer.enc = enc
		peer.eol = eol
		peer.savedEnc = enc
		peer.savedEOL = eol
		peer.metaDirty = false
		peer.metaVer++
	}
}

// syncPeerAfterLoad propagates reloaded document metadata and clamps peer
// selections to the refreshed shared buffer length.
func (w *Workbench) syncPeerAfterLoad(t *docTab) {
	for _, peer := range w.peerTabs(t) {
		peer.enc = t.enc
		peer.eol = t.eol
		peer.indent = t.indent
		peer.stamp = t.stamp
		peer.size = t.size
		peer.savedEnc = t.savedEnc
		peer.savedEOL = t.savedEOL
		peer.metaDirty = t.metaDirty
		peer.metaVer++
		peer.deleted = t.deleted
		peer.err = t.err
		peer.saveErr = t.saveErr
		peer.conflict = t.conflict
		peer.force = t.force
		peer.info = t.info
		if t.kind == kindText && t.st != nil {
			if peer.st != nil {
				peer.st.ReadOnly = t.st.ReadOnly
				if peer.st.Buffer == t.st.Buffer {
					n := peer.st.Buffer.Len()
					sels := peer.st.Selections()
					for i := range sels {
						sels[i].Anchor = min(sels[i].Anchor, n)
						sels[i].Head = min(sels[i].Head, n)
					}
					if len(sels) > 0 {
						peer.st.SetSelections(sels...)
					}
				}
			}
		}
	}
}

// insertIndexForGroup returns the insertion index in w.tabs right after group
// gi's active tab, or len(w.tabs) if group gi has no active tab.
func (w *Workbench) insertIndexForGroup(gi int) int {
	if activeID := w.activeTabIDIn(gi); activeID != 0 {
		for i, t := range w.tabs {
			if t.id == activeID {
				return i + 1
			}
		}
	}
	return len(w.tabs)
}

// splitActiveEditor splits the active tab of the active group into the other group.
func (w *Workbench) splitActiveEditor() {
	if id := w.activeTabIDIn(w.activeGroup); id != 0 {
		w.splitTab(id)
	}
}

// splitTab opens tab id in the opposite editor group, opening split mode if
// closed, sharing *editor.Buffer for text files, and activating the other group.
func (w *Workbench) splitTab(id int) {
	src := w.tab(id)
	if src == nil {
		return
	}
	dst := 1 - src.group
	w.bottomMax = false
	w.nav.Visit(w.place())
	w.splitOpen = true

	if existing := w.tabForInGroup(src.path, dst); existing != nil {
		w.activeGroup = dst
		w.groupActive[dst] = existing.id
		w.active = existing.id
		w.tabGroup[dst].tabRevealID = existing.id
		w.focusGroupPending = dst + 1
		return
	}

	nt := &docTab{id: w.nextID, group: dst, path: src.path, preview: false}
	w.nextID++
	at := w.insertIndexForGroup(dst)
	w.tabs = slices.Insert(w.tabs, at, nt)
	w.populatePeerTab(nt, src)

	w.activeGroup = dst
	w.groupActive[dst] = nt.id
	w.active = nt.id
	w.tabGroup[dst].tabRevealID = nt.id
	w.focusGroupPending = dst + 1
}

// openFileToSide opens path in the opposite editor group, opening split mode if
// closed, and activates that group. When no tabs are open yet, it opens in
// group 0 to avoid leaving an empty primary pane.
func (w *Workbench) openFileToSide(path string, preview bool) {
	if len(w.tabs) == 0 {
		w.openFileInGroup(path, preview, 0)
		return
	}
	dst := 1 - w.activeGroup
	w.splitOpen = true
	w.openFileInGroup(path, preview, dst)
	w.focusGroupPending = dst + 1
}

// moveActiveToOtherGroup moves the active tab of the active group to the other group.
func (w *Workbench) moveActiveToOtherGroup() {
	if id := w.activeTabIDIn(w.activeGroup); id != 0 {
		w.moveTabToOtherGroup(id)
	}
}

// moveTabToOtherGroup moves tab id to the opposite editor group. If the target
// group already has a tab for the same path, that tab is activated and the moved
// duplicate is dropped without losing unsaved edits.
func (w *Workbench) moveTabToOtherGroup(id int) {
	t := w.tab(id)
	if t == nil {
		return
	}
	srcGroup := t.group
	srcTabs := w.groupTabs(srcGroup)
	if !w.splitOpen && len(srcTabs) <= 1 {
		return
	}
	dstGroup := 1 - srcGroup
	w.bottomMax = false

	if existing := w.tabForInGroup(t.path, dstGroup); existing != nil {
		if !t.preview {
			existing.preview = false
		}
		w.activeGroup = dstGroup
		w.groupActive[dstGroup] = existing.id
		w.active = existing.id
		w.dropTabs([]int{t.id})
		if w.hasTab(existing) {
			w.activate(existing.id, false)
			w.tabGroup[existing.group].tabRevealID = existing.id
			w.focusGroupPending = existing.group + 1
		}
		return
	}

	srcIdx := slices.Index(srcTabs, t)
	t.group = dstGroup
	w.splitOpen = true

	if w.groupActive[srcGroup] == t.id {
		rem := w.groupTabs(srcGroup)
		if len(rem) > 0 {
			w.groupActive[srcGroup] = rem[min(max(srcIdx, 0), len(rem)-1)].id
		} else {
			w.groupActive[srcGroup] = 0
		}
	}

	w.activeGroup = dstGroup
	w.groupActive[dstGroup] = t.id
	w.active = t.id
	w.reconcileGroups()
	w.tabGroup[w.activeGroup].tabRevealID = t.id
	w.focusGroupPending = w.activeGroup + 1
}

// focusOtherGroup switches active focus to the other editor group when split.
func (w *Workbench) focusOtherGroup() {
	if !w.splitOpen {
		return
	}
	other := 1 - w.activeGroup
	w.setActiveGroup(other)
	w.focusGroupPending = other + 1
}

// closeGroup closes all tabs in editor group gi, prompting for unsaved changes
// whose buffer has no surviving view in the other group.
func (w *Workbench) closeGroup(gi int) {
	ids := w.groupTabIDs(gi)
	if len(ids) == 0 {
		w.reconcileGroups()
		return
	}
	w.closeTabs(ids)
}

// editorGroupPane renders one complete editor group (optional active indicator
// hairline when split, tab bar, path bar, and editor area).
func (w *Workbench) editorGroupPane(c *ui.Context, p *theme.Palette, gi int, width float32, grow bool) {
	gs := strconv.Itoa(gi)
	maxed := w.bottomOpen && w.bottomMax
	pane := ui.Column(c.Key("editor-group-" + gs)).Bind(&w.paneHandles[gi]).
		MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Background(p.Base)
	switch {
	case !w.splitOpen && maxed:
		pane.Shrink(0)
	case grow:
		pane.Grow(1)
	default:
		pane.Width(width).Shrink(0)
	}
	pane.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown && w.splitOpen && w.activeGroup != gi {
			w.setActiveGroup(gi)
		}
		return false
	})
	pane.Children(func() {
		if w.splitOpen {
			barColor := p.Chrome
			if gi == w.activeGroup {
				barColor = p.Accent
			}
			ui.Box(c).Height(theme.Space2).Shrink(0).Background(barColor)
		}
		w.tabBarFor(c, p, gi)
		w.pathBarFor(c, p, gi)
		if !maxed {
			area := ui.Column(c.Key("editor-pane-" + gs)).Grow(1).MinHeight(0).AlignItems(ui.Stretch).
				Children(func() { w.editorAreaFor(c, p, gi) })
			if !w.splitOpen || gi == w.activeGroup {
				w.defPickerView(c, p, area)
			}
		}
	})
}

// editorSplitArea renders either single group 0 or side-by-side Group 0 +
// draggable vertical Splitter + Group 1 when w.splitOpen is true.
func (w *Workbench) editorSplitArea(c *ui.Context, p *theme.Palette) {
	w.syncGroupState()
	if !w.splitOpen {
		w.paneFocused[0], w.paneFocused[1] = false, false
		w.editorGroupPane(c, p, 0, 0, true)
		return
	}

	// Track keyboard focus transitions into either split pane so clicking or
	// tabbing into an inactive pane activates that group automatically.
	for gi := range 2 {
		focused := w.paneHandles[gi].FocusWithin(c)
		if focused && !w.paneFocused[gi] && w.activeGroup != gi {
			w.setActiveGroup(gi)
		}
		w.paneFocused[gi] = focused
	}

	w.splitRatio = clampSplitRatio(w.splitRatio)
	availW := w.splitArea.Bounds(c).W
	if availW > 0 {
		w.splitCenterWidth = availW
	} else {
		// Before the split container commits its first bounds, estimate width
		// from window size and request one follow-up frame to snap cleanly.
		winW, _ := c.Size()
		est := winW - theme.RailWidth
		if w.leftOpen {
			est -= w.leftWidth
		}
		if est > 0 {
			availW = est
		}
		if !w.splitInit {
			w.splitInit = true
			c.Services().Invalidate()
		}
	}

	spec := computeEditorSplitLayout(availW, w.splitRatio)
	row := ui.Row(c.Key("editor-split-area")).Bind(&w.splitArea).MinWidth(0).MinHeight(0).
		AlignItems(ui.Stretch)
	if w.bottomOpen && w.bottomMax {
		row.Shrink(0)
	} else {
		row.Grow(1)
	}
	row.Children(func() {
		if spec.leftW > 0 {
			w.splitLeftPx = spec.leftW
			split := Splitter{
				Value: &w.splitLeftPx,
				Min:   spec.minW,
				Max:   spec.maxW,
				Reset: spec.resetW,
				Label: splitLabelResizeEditors(),
			}
			w.editorGroupPane(c, p, 0, split.Size(), false)
			split.Build(c.Key("split-editors"))
			if availW > 0 {
				w.splitRatio = clampSplitRatio(w.splitLeftPx / availW)
			}
			w.editorGroupPane(c, p, 1, 0, true)
		} else {
			w.editorGroupPane(c, p, 0, 0, true)
			ui.Box(c).Width(theme.Hairline).Shrink(0).Background(p.Line)
			w.editorGroupPane(c, p, 1, 0, true)
		}
	})
}
