package app

import (
	"slices"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/settings"
)

// columnSelState tracks active rectangular column selection state for a tab
// when editor.selectionMode is "column".
type columnSelState struct {
	// Keyboard or committed rectangular selection range in visual columns.
	active     bool
	anchorLine int
	anchorCol  int
	headLine   int
	headCol    int
	bufVer     uint64
	lastSels   []editor.Selection

	// Primary mouse drag state for converting pointer drags into column blocks.
	mousePending   bool
	mouseDown      bool
	mouseDragDirty bool
	mouseBufVer    uint64
	mouseAnchorOff int
	mouseAnchor    editor.Pos
}

func (s *columnSelState) reset() {
	*s = columnSelState{}
}

// applyEditorOptions maps the workbench's editor display settings onto st.
func applyEditorOptions(st *editor.State, s settings.Settings, wrap bool) {
	st.SoftWrap = wrap
	st.WrapColumn = s.EditorWordWrapColumn
	st.Whitespace = editorWhitespaceOf(s.EditorRenderWhitespace)
	st.CursorShape = editorCursorShapeOf(s.EditorCursorShape)
	st.NoIndentGuides = !s.EditorIndentGuides
	st.NoScrollPastEnd = !s.EditorScrollPastEnd
}

// editorWhitespaceOf maps editor.renderWhitespace to MyGo's editor.Whitespace.
func editorWhitespaceOf(mode string) editor.Whitespace {
	switch mode {
	case "none":
		return editor.WhitespaceNone
	case "all":
		return editor.WhitespaceAll
	case "trailing":
		return editor.WhitespaceTrailing
	case "boundary":
		return editor.WhitespaceBoundary
	default:
		return editor.WhitespaceSelection
	}
}

// editorCursorShapeOf maps editor.cursorShape to MyGo's editor.CursorShape.
func editorCursorShapeOf(shape string) editor.CursorShape {
	switch shape {
	case "block":
		return editor.CursorBlock
	case "underline":
		return editor.CursorUnderline
	default:
		return editor.CursorBar
	}
}

// editorSelectionModeIsColumn reports whether column selection mode is active.
func editorSelectionModeIsColumn(mode string) bool {
	return mode == "column"
}

// colAtByte returns the visual/rune column of byteOff within line, expanding
// tabs to tabSize columns without splitting multi-byte UTF-8 runes.
func colAtByte(line string, byteOff, tabSize int) int {
	if byteOff <= 0 {
		return 0
	}
	if tabSize <= 0 {
		tabSize = 4
	}
	col := 0
	for i := 0; i < len(line) && i < byteOff; {
		r, sz := utf8.DecodeRuneInString(line[i:])
		if r == '\t' {
			col += tabSize - (col % tabSize)
		} else {
			col++
		}
		i += sz
	}
	return col
}

// lineColLen returns the total visual/rune column width of line.
func lineColLen(line string, tabSize int) int {
	return colAtByte(line, len(line), tabSize)
}

// byteAtCol maps visual/rune column targetCol to a valid UTF-8 byte offset
// within line, clamping to [0, len(line)].
func byteAtCol(line string, targetCol, tabSize int) int {
	if targetCol <= 0 {
		return 0
	}
	if tabSize <= 0 {
		tabSize = 4
	}
	col := 0
	for i := 0; i < len(line); {
		if col >= targetCol {
			return i
		}
		r, sz := utf8.DecodeRuneInString(line[i:])
		nextCol := col + 1
		if r == '\t' {
			nextCol = col + tabSize - (col % tabSize)
		}
		if nextCol > targetCol {
			return i
		}
		col = nextCol
		i += sz
	}
	return len(line)
}

// nextColOnLine returns the visual column after stepping right one rune from
// curCol on line (or curCol+1 if already at or past line's end).
func nextColOnLine(line string, curCol, tabSize int) int {
	if tabSize <= 0 {
		tabSize = 4
	}
	if curCol < 0 {
		return 0
	}
	col := 0
	for i := 0; i < len(line); {
		r, sz := utf8.DecodeRuneInString(line[i:])
		nextCol := col + 1
		if r == '\t' {
			nextCol = col + tabSize - (col % tabSize)
		}
		if nextCol > curCol {
			return nextCol
		}
		col = nextCol
		i += sz
	}
	return curCol + 1
}

// prevColOnLine returns the visual column after stepping left one rune from
// curCol on line (or curCol-1 when stepping back from virtual space past EOL).
func prevColOnLine(line string, curCol, tabSize int) int {
	if curCol <= 0 {
		return 0
	}
	if tabSize <= 0 {
		tabSize = 4
	}
	if curCol > lineColLen(line, tabSize) {
		return curCol - 1
	}
	col := 0
	prev := 0
	for i := 0; i < len(line); {
		r, sz := utf8.DecodeRuneInString(line[i:])
		nextCol := col + 1
		if r == '\t' {
			nextCol = col + tabSize - (col % tabSize)
		}
		if nextCol >= curCol {
			return col
		}
		prev = col
		col = nextCol
		i += sz
	}
	return prev
}

// maxLineColInRange returns the maximum visual column width of lines between
// a and b inclusive.
func maxLineColInRange(buf *editor.Buffer, a, b, tabSize int) int {
	lo, hi := min(a, b), max(a, b)
	lo = max(0, lo)
	hi = min(buf.LineCount()-1, hi)
	best := 0
	for line := lo; line <= hi; line++ {
		if n := lineColLen(buf.Line(line), tabSize); n > best {
			best = n
		}
	}
	return best
}

// rectangularSelections computes rectangular column selections between anchor
// and head in buf. The head line's selection is placed last so it becomes the
// primary selection when passed to editor.State.SetSelections.
func rectangularSelections(buf *editor.Buffer, anchor, head editor.Pos) []editor.Selection {
	return rectangularSelectionsTab(buf, anchor, head, 4)
}

func rectangularSelectionsTab(buf *editor.Buffer, anchor, head editor.Pos, tabSize int) []editor.Selection {
	if buf == nil || buf.LineCount() == 0 {
		return nil
	}
	nLines := buf.LineCount()
	anchorLine := max(0, min(anchor.Line, nLines-1))
	headLine := max(0, min(head.Line, nLines-1))
	anchorCol := colAtByte(buf.Line(anchorLine), anchor.Col, tabSize)
	headCol := colAtByte(buf.Line(headLine), head.Col, tabSize)
	return rectangularSelectionsByCol(buf, anchorLine, anchorCol, headLine, headCol, tabSize)
}

func rectangularSelectionsByCol(buf *editor.Buffer, anchorLine, anchorCol, headLine, headCol, tabSize int) []editor.Selection {
	if buf == nil || buf.LineCount() == 0 {
		return nil
	}
	nLines := buf.LineCount()
	anchorLine = max(0, min(anchorLine, nLines-1))
	headLine = max(0, min(headLine, nLines-1))
	anchorCol = max(0, anchorCol)
	headCol = max(0, headCol)

	minCol := min(anchorCol, headCol)
	zeroWidth := anchorCol == headCol
	step := 1
	if headLine < anchorLine {
		step = -1
	}

	span := headLine - anchorLine
	if span < 0 {
		span = -span
	}
	sels := make([]editor.Selection, 0, span+1)
	for line := anchorLine; ; line += step {
		text := buf.Line(line)
		cols := lineColLen(text, tabSize)
		if !zeroWidth && cols < minCol && line != anchorLine && line != headLine {
			if line == headLine {
				break
			}
			continue
		}
		lineStart := buf.Offset(editor.Pos{Line: line, Col: 0})
		aByte := byteAtCol(text, anchorCol, tabSize)
		hByte := byteAtCol(text, headCol, tabSize)
		sels = append(sels, editor.Selection{
			Anchor: lineStart + aByte,
			Head:   lineStart + hByte,
		})
		if line == headLine {
			break
		}
	}
	return sels
}

// columnSelectionInput hooks keyboard and pointer input before MyGo's editor
// when editor.selectionMode is "column".
func (w *Workbench) columnSelectionInput(t *docTab, ev ui.InputEvent) bool {
	if t == nil || t.st == nil || t.st.Buffer == nil {
		return false
	}
	if !editorSelectionModeIsColumn(w.set.EditorSelectionMode) {
		t.colSel.reset()
		return false
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button == 0 && ev.Mods == 0 && ev.Clicks <= 1 {
			t.colSel.reset()
			t.colSel.mousePending = true
			return false
		}
		t.colSel.reset()
		return false
	case ui.InputPointerMove:
		if t.colSel.mousePending {
			w.captureColumnMouseAnchor(t)
		}
		if t.colSel.mouseDown && ev.Button == 0 {
			t.colSel.mouseDragDirty = true
		}
		return false
	case ui.InputScroll:
		if t.colSel.mouseDown {
			t.colSel.mouseDragDirty = true
		}
		return false
	case ui.InputPointerUp:
		if ev.Canceled {
			t.colSel.reset()
			return false
		}
		if t.colSel.mousePending {
			t.colSel.mousePending = false
			return false
		}
		if t.colSel.mouseDown {
			if t.colSel.mouseDragDirty {
				w.syncColumnDrag(t)
			}
			t.colSel.mouseDown = false
			t.colSel.mouseDragDirty = false
		}
		return false
	case ui.InputText:
		t.colSel.active = false
		t.colSel.lastSels = nil
		return false
	case ui.InputKeyDown:
		if ev.Key == ui.KeyUnknown {
			return false
		}
		if ev.Mods == ui.Shift {
			switch ev.Key {
			case ui.KeyUp, ui.KeyDown, ui.KeyLeft, ui.KeyRight:
				return w.stepColumnSelection(t, ev.Key)
			}
		}
		switch ev.Key {
		case ui.KeyUp, ui.KeyDown, ui.KeyLeft, ui.KeyRight,
			ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown,
			ui.KeyEscape, ui.KeyBackspace, ui.KeyDelete, ui.KeyEnter, ui.KeyTab:
			t.colSel.active = false
			t.colSel.lastSels = nil
		}
		return false
	}
	return false
}

// captureColumnMouseAnchor records the caret placed by MyGo's editor on an
// unmodified primary click in the text area. Non-empty selections (e.g. gutter
// line-select clicks) are ignored so their native behavior stays intact.
func (w *Workbench) captureColumnMouseAnchor(t *docTab) {
	if !t.colSel.mousePending || t.st == nil || t.st.Buffer == nil {
		return
	}
	t.colSel.mousePending = false
	sels := t.st.Selections()
	if len(sels) == 1 && sels[0].Empty() {
		off := sels[0].Anchor
		t.colSel.mouseDown = true
		t.colSel.mouseBufVer = t.st.Buffer.Version()
		t.colSel.mouseAnchorOff = off
		t.colSel.mouseAnchor = t.st.Buffer.Pos(off)
	}
}

// syncColumnDrag converts an active primary mouse drag into live rectangular
// column selections right before the editor renders the frame.
func (w *Workbench) syncColumnDrag(t *docTab) {
	if t == nil || t.st == nil || t.st.Buffer == nil {
		return
	}
	if !editorSelectionModeIsColumn(w.set.EditorSelectionMode) {
		t.colSel.reset()
		return
	}
	if t.colSel.mousePending {
		w.captureColumnMouseAnchor(t)
	}
	if !t.colSel.mouseDown || !t.colSel.mouseDragDirty {
		return
	}
	t.colSel.mouseDragDirty = false
	buf := t.st.Buffer
	if buf.Version() != t.colSel.mouseBufVer {
		t.colSel.reset()
		return
	}
	sels := t.st.Selections()
	if len(sels) != 1 || sels[0].Anchor != t.colSel.mouseAnchorOff {
		return
	}
	tabSize := t.st.TabSize
	if tabSize <= 0 {
		tabSize = 4
	}
	anchorPos := t.colSel.mouseAnchor
	headPos := buf.Pos(sels[0].Head)
	if anchorPos.Line >= buf.LineCount() || headPos.Line >= buf.LineCount() {
		t.colSel.reset()
		return
	}
	anchorCol := colAtByte(buf.Line(anchorPos.Line), anchorPos.Col, tabSize)
	headCol := colAtByte(buf.Line(headPos.Line), headPos.Col, tabSize)
	if anchorPos.Line != headPos.Line {
		rect := rectangularSelectionsByCol(buf, anchorPos.Line, anchorCol, headPos.Line, headCol, tabSize)
		if len(rect) > 0 {
			t.st.SetSelections(rect...)
			t.colSel.active = true
			t.colSel.anchorLine = anchorPos.Line
			t.colSel.anchorCol = anchorCol
			t.colSel.headLine = headPos.Line
			t.colSel.headCol = headCol
			t.colSel.bufVer = buf.Version()
			t.colSel.lastSels = t.st.Selections()
		}
		return
	}
	if anchorCol != headCol {
		t.colSel.active = true
		t.colSel.anchorLine = anchorPos.Line
		t.colSel.anchorCol = anchorCol
		t.colSel.headLine = headPos.Line
		t.colSel.headCol = headCol
		t.colSel.bufVer = buf.Version()
		t.colSel.lastSels = t.st.Selections()
	} else {
		t.colSel.active = false
		t.colSel.lastSels = nil
	}
}

// stepColumnSelection extends or contracts t's rectangular selection by one
// Shift+Arrow step.
func (w *Workbench) stepColumnSelection(t *docTab, key ui.Key) bool {
	buf := t.st.Buffer
	if buf == nil || buf.LineCount() == 0 {
		return false
	}
	tabSize := t.st.TabSize
	if tabSize <= 0 {
		tabSize = 4
	}
	cs := &t.colSel
	if cs.active && (cs.bufVer != buf.Version() || !slices.Equal(t.st.Selections(), cs.lastSels)) {
		cs.active = false
		cs.lastSels = nil
	}
	if !cs.active {
		primary := t.st.Selection()
		aPos := buf.Pos(primary.Anchor)
		hPos := buf.Pos(primary.Head)
		cs.anchorLine = aPos.Line
		cs.anchorCol = colAtByte(buf.Line(aPos.Line), aPos.Col, tabSize)
		cs.headLine = hPos.Line
		cs.headCol = colAtByte(buf.Line(hPos.Line), hPos.Col, tabSize)
		cs.active = true
	}
	nLines := buf.LineCount()
	switch key {
	case ui.KeyUp:
		if cs.headLine > 0 {
			cs.headLine--
		}
	case ui.KeyDown:
		if cs.headLine < nLines-1 {
			cs.headLine++
		}
	case ui.KeyLeft:
		if cs.headCol > 0 {
			cs.headCol = prevColOnLine(buf.Line(cs.headLine), cs.headCol, tabSize)
		}
	case ui.KeyRight:
		headText := buf.Line(cs.headLine)
		if cs.headCol < lineColLen(headText, tabSize) {
			cs.headCol = nextColOnLine(headText, cs.headCol, tabSize)
		} else if cs.headCol < maxLineColInRange(buf, cs.anchorLine, cs.headLine, tabSize) {
			cs.headCol++
		}
	default:
		return false
	}
	rect := rectangularSelectionsByCol(buf, cs.anchorLine, cs.anchorCol, cs.headLine, cs.headCol, tabSize)
	if len(rect) > 0 {
		t.st.SetSelections(rect...)
		cs.bufVer = buf.Version()
		cs.lastSels = t.st.Selections()
	}
	return true
}
