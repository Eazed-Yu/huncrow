package app

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/settings"
	"github.com/Licoy/huncrow/internal/theme"
)

func makeColumnTestWorkbench(text string, mode string) (*Workbench, *docTab) {
	w := New(Options{})
	w.set.EditorSelectionMode = mode
	w.set.EditorWordWrap = false
	w.wrap = false
	w.set.EditorTabSize = 4
	w.set.EditorInsertSpaces = true
	w.set.EditorLineNumbers = true

	buf := editor.NewBuffer(text)
	tab := &docTab{
		id:       1,
		path:     "/tmp/sample.txt",
		kind:     kindText,
		enc:      document.UTF8,
		eol:      document.LF,
		savedEnc: document.UTF8,
		savedEOL: document.LF,
	}
	tab.st = &editor.State{
		Buffer:  buf,
		OnInput: func(ev ui.InputEvent) bool { return w.editorInputFor(tab, ev) },
		Label:   tab.name(),
	}
	w.tabs = []*docTab{tab}
	w.active = tab.id
	w.groupActive[0] = tab.id
	return w, tab
}

func TestEditorOptionsConfigure(t *testing.T) {
	w, tab := makeColumnTestWorkbench("hello world\n", "line")

	// Verify defaults map cleanly.
	w.set = settings.Defaults()
	w.wrap = w.set.EditorWordWrap
	w.configure(tab, &theme.Light)
	if tab.st.SoftWrap != false {
		t.Fatalf("default SoftWrap = %v; want false", tab.st.SoftWrap)
	}
	if tab.st.WrapColumn != 0 {
		t.Fatalf("default WrapColumn = %d; want 0", tab.st.WrapColumn)
	}
	if tab.st.Whitespace != editor.WhitespaceSelection {
		t.Fatalf("default Whitespace = %v; want WhitespaceSelection", tab.st.Whitespace)
	}
	if tab.st.CursorShape != editor.CursorBar {
		t.Fatalf("default CursorShape = %v; want CursorBar", tab.st.CursorShape)
	}
	if tab.st.NoIndentGuides != false {
		t.Fatalf("default NoIndentGuides = %v; want false", tab.st.NoIndentGuides)
	}
	if tab.st.NoScrollPastEnd != false {
		t.Fatalf("default NoScrollPastEnd = %v; want false", tab.st.NoScrollPastEnd)
	}

	// Verify all whitespace modes.
	wsCases := []struct {
		setting string
		want    editor.Whitespace
	}{
		{"selection", editor.WhitespaceSelection},
		{"none", editor.WhitespaceNone},
		{"all", editor.WhitespaceAll},
		{"trailing", editor.WhitespaceTrailing},
		{"boundary", editor.WhitespaceBoundary},
		{"unknown", editor.WhitespaceSelection},
	}
	for _, tc := range wsCases {
		w.set.EditorRenderWhitespace = tc.setting
		w.configure(tab, &theme.Dark)
		if tab.st.Whitespace != tc.want {
			t.Errorf("EditorRenderWhitespace=%q -> %v; want %v", tc.setting, tab.st.Whitespace, tc.want)
		}
	}

	// Verify all cursor shapes.
	csCases := []struct {
		setting string
		want    editor.CursorShape
	}{
		{"bar", editor.CursorBar},
		{"block", editor.CursorBlock},
		{"underline", editor.CursorUnderline},
		{"unknown", editor.CursorBar},
	}
	for _, tc := range csCases {
		w.set.EditorCursorShape = tc.setting
		w.configure(tab, &theme.Light)
		if tab.st.CursorShape != tc.want {
			t.Errorf("EditorCursorShape=%q -> %v; want %v", tc.setting, tab.st.CursorShape, tc.want)
		}
	}

	// Verify wrap, wrap column, indent guides, scroll past end, and column-mode state reset.
	w.set.EditorWordWrap = true
	w.wrap = true
	w.set.EditorWordWrapColumn = 80
	w.set.EditorIndentGuides = false
	w.set.EditorScrollPastEnd = false
	w.set.EditorSelectionMode = "column"
	tab.colSel.active = true
	w.configure(tab, &theme.Dark)

	if !tab.st.SoftWrap || tab.st.WrapColumn != 80 {
		t.Fatalf("SoftWrap=%v WrapColumn=%d; want true, 80", tab.st.SoftWrap, tab.st.WrapColumn)
	}
	if !tab.st.NoIndentGuides {
		t.Fatalf("NoIndentGuides = false; want true when EditorIndentGuides=false")
	}
	if !tab.st.NoScrollPastEnd {
		t.Fatalf("NoScrollPastEnd = false; want true when EditorScrollPastEnd=false")
	}
	if !tab.colSel.active {
		t.Fatalf("colSel.active should stay true while EditorSelectionMode=column")
	}

	// Switching selection mode back to "line" resets colSel state.
	w.set.EditorSelectionMode = "line"
	w.configure(tab, &theme.Dark)
	if tab.colSel.active {
		t.Fatalf("colSel.active should be cleared when EditorSelectionMode=line")
	}
}

func TestRectangularSelections(t *testing.T) {
	t.Run("ASCII left-to-right and right-to-left", func(t *testing.T) {
		buf := editor.NewBuffer("abcdef\n123456\nxyzuvw")
		// Left-to-right downward: (0,1) -> (2,4)
		sels := rectangularSelections(buf, editor.Pos{Line: 0, Col: 1}, editor.Pos{Line: 2, Col: 4})
		if len(sels) != 3 {
			t.Fatalf("len(sels) = %d; want 3", len(sels))
		}
		want := []string{"bcd", "234", "yzu"}
		for i, s := range sels {
			if s.Anchor >= s.Head {
				t.Errorf("sel[%d] expected Anchor < Head, got %+v", i, s)
			}
			if got := buf.Slice(s.Start(), s.End()); got != want[i] {
				t.Errorf("sel[%d] = %q; want %q", i, got, want[i])
			}
		}

		// Right-to-left upward: (2,4) -> (0,1)
		selsRev := rectangularSelections(buf, editor.Pos{Line: 2, Col: 4}, editor.Pos{Line: 0, Col: 1})
		if len(selsRev) != 3 {
			t.Fatalf("len(selsRev) = %d; want 3", len(selsRev))
		}
		// Anchor line (2) first, head line (0) last so head line becomes primary.
		wantRev := []string{"yzu", "234", "bcd"}
		for i, s := range selsRev {
			if s.Anchor <= s.Head {
				t.Errorf("selsRev[%d] expected Anchor > Head, got %+v", i, s)
			}
			if got := buf.Slice(s.Start(), s.End()); got != wantRev[i] {
				t.Errorf("selsRev[%d] = %q; want %q", i, got, wantRev[i])
			}
		}
		st := &editor.State{Buffer: buf}
		st.SetSelections(selsRev...)
		if got := st.CursorPos(); got != (editor.Pos{Line: 0, Col: 1}) {
			t.Fatalf("primary CursorPos = %+v; want {Line:0 Col:1}", got)
		}
	})

	t.Run("UTF-8 CJK preserves rune boundaries", func(t *testing.T) {
		buf := editor.NewBuffer("你好世界\n一二三四\n甲乙丙丁")
		// Byte 3 on line 0 is rune col 1; byte 9 on line 2 is rune col 3.
		sels := rectangularSelections(buf, editor.Pos{Line: 0, Col: 3}, editor.Pos{Line: 2, Col: 9})
		if len(sels) != 3 {
			t.Fatalf("len(sels) = %d; want 3", len(sels))
		}
		want := []string{"好世", "二三", "乙丙"}
		for i, s := range sels {
			got := buf.Slice(s.Start(), s.End())
			if !utf8.ValidString(got) {
				t.Errorf("sel[%d] produced invalid UTF-8: %q", i, got)
			}
			if got != want[i] {
				t.Errorf("sel[%d] = %q; want %q", i, got, want[i])
			}
		}
	})

	t.Run("Short intermediate lines skipped for non-zero-width blocks", func(t *testing.T) {
		buf := editor.NewBuffer("0123456789\nab\nABCDEFGHIJ")
		sels := rectangularSelections(buf, editor.Pos{Line: 0, Col: 3}, editor.Pos{Line: 2, Col: 6})
		if len(sels) != 2 {
			t.Fatalf("len(sels) = %d; want 2 (short middle line skipped)", len(sels))
		}
		if got := buf.Slice(sels[0].Start(), sels[0].End()); got != "345" {
			t.Errorf("sels[0] = %q; want 345", got)
		}
		if got := buf.Slice(sels[1].Start(), sels[1].End()); got != "DEF" {
			t.Errorf("sels[1] = %q; want DEF", got)
		}
	})

	t.Run("Zero-width vertical multi-cursor clamps cleanly across short lines", func(t *testing.T) {
		buf := editor.NewBuffer("hello world\nhi\nhello again")
		sels := rectangularSelections(buf, editor.Pos{Line: 0, Col: 5}, editor.Pos{Line: 2, Col: 5})
		if len(sels) != 3 {
			t.Fatalf("len(sels) = %d; want 3 vertical carets", len(sels))
		}
		wantPos := []editor.Pos{{Line: 0, Col: 5}, {Line: 1, Col: 2}, {Line: 2, Col: 5}}
		for i, s := range sels {
			if !s.Empty() {
				t.Errorf("sel[%d] expected empty caret, got %+v", i, s)
			}
			if got := buf.Pos(s.Head); got != wantPos[i] {
				t.Errorf("sel[%d] pos = %+v; want %+v", i, got, wantPos[i])
			}
		}
	})

	t.Run("Tabs expand consistently with spaces", func(t *testing.T) {
		buf := editor.NewBuffer("\tfoo\n    bar")
		// Byte 1 on line 0 is after "\t" (visual col 4); byte 7 on line 1 is end of "    bar" (visual col 7).
		sels := rectangularSelections(buf, editor.Pos{Line: 0, Col: 1}, editor.Pos{Line: 1, Col: 7})
		if len(sels) != 2 {
			t.Fatalf("len(sels) = %d; want 2", len(sels))
		}
		if got := buf.Slice(sels[0].Start(), sels[0].End()); got != "foo" {
			t.Errorf("line 0 = %q; want foo", got)
		}
		if got := buf.Slice(sels[1].Start(), sels[1].End()); got != "bar" {
			t.Errorf("line 1 = %q; want bar", got)
		}
	})
}

func TestColumnSelectionKeyboard(t *testing.T) {
	text := "abcdef\n123456\nxyzuvw\n"
	w, tab := makeColumnTestWorkbench(text, "column")
	tt := ui.NewTester(w.View, 900, 600)

	// Focus editor and place caret at (0, 1).
	tt.ClickAt(tab.editorBounds.X+120, tab.editorBounds.Y+20)
	tab.st.GoTo(editor.Pos{Line: 0, Col: 1})
	tt.Frame()

	// Shift+Down -> vertical carets at col 1 on lines 0 and 1.
	tt.Key(ui.Shift, ui.KeyDown)
	sels := tab.st.Selections()
	if len(sels) != 2 {
		t.Fatalf("after Shift+Down: len(sels) = %d; want 2", len(sels))
	}
	if !sels[0].Empty() || !sels[1].Empty() {
		t.Fatalf("expected vertical empty carets, got %+v", sels)
	}

	// Shift+Right twice -> selects col 1..3 ("bc" and "23").
	tt.Key(ui.Shift, ui.KeyRight)
	tt.Key(ui.Shift, ui.KeyRight)
	if got := tab.st.SelectedText(); got != "bc\n23" {
		t.Fatalf("after Shift+Right x2: SelectedText = %q; want %q", got, "bc\n23")
	}

	// Shift+Down -> extends to line 2 ("bc", "23", "yz").
	tt.Key(ui.Shift, ui.KeyDown)
	if got := tab.st.SelectedText(); got != "bc\n23\nyz" {
		t.Fatalf("after Shift+Down: SelectedText = %q; want %q", got, "bc\n23\nyz")
	}

	// Shift+Up -> contracts back to lines 0..1 ("bc", "23").
	tt.Key(ui.Shift, ui.KeyUp)
	if got := tab.st.SelectedText(); got != "bc\n23" {
		t.Fatalf("after Shift+Up: SelectedText = %q; want %q", got, "bc\n23")
	}

	// Escape resets column selection tracking cleanly.
	tt.Key(0, ui.KeyEscape)
	if tab.colSel.active {
		t.Fatalf("Escape should clear colSel.active")
	}

	// Typing into a zero-width vertical column selection edits every selected line.
	tab.st.GoTo(editor.Pos{Line: 0, Col: 0})
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyDown)
	tt.Key(ui.Shift, ui.KeyDown)
	tt.Type("> ")
	if got := tab.st.Buffer.String(); got != "> abcdef\n> 123456\n> xyzuvw\n" {
		t.Fatalf("typing into column carets gave %q", got)
	}
	if tab.colSel.active {
		t.Fatalf("typing should clear colSel.active")
	}

	// Virtual column width is preserved when stepping Shift+Down across a short line.
	tab.st.Buffer.Reset("0123456789\na\nABCDEFGHIJ\n")
	tab.st.GoTo(editor.Pos{Line: 0, Col: 3})
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyRight)
	tt.Key(ui.Shift, ui.KeyRight)
	tt.Key(ui.Shift, ui.KeyDown)
	tt.Key(ui.Shift, ui.KeyDown)
	if got := tab.st.SelectedText(); got != "34\nDE" {
		t.Fatalf("Shift+Down across short line: SelectedText = %q; want %q", got, "34\nDE")
	}

	// Switch to line mode and verify Shift+Down produces a single linear selection.
	tab.st.Buffer.Reset(text)
	w.set.EditorSelectionMode = "line"
	tab.st.GoTo(editor.Pos{Line: 0, Col: 1})
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyDown)
	sels = tab.st.Selections()
	if len(sels) != 1 {
		t.Fatalf("line mode Shift+Down: len(sels) = %d; want 1", len(sels))
	}
	if got := tab.st.SelectedText(); got != "bcdef\n1" {
		t.Fatalf("line mode Shift+Down: SelectedText = %q; want %q", got, "bcdef\n1")
	}
}

func TestColumnSelectionMouseDrag(t *testing.T) {
	lines := []string{
		"alpha_0123456789",
		"bravo_0123456789",
		"charl_0123456789",
		"delta_0123456789",
	}
	text := strings.Join(lines, "\n") + "\n"
	w, tab := makeColumnTestWorkbench(text, "column")
	tt := ui.NewTester(w.View, 900, 600)

	b := tab.editorBounds
	if b.W <= 0 || b.H <= 0 {
		t.Fatalf("expected non-empty editorBounds, got %+v", b)
	}

	// Drag diagonally across lines 0..2 inside the text region (past the gutter),
	// moving through an intermediate point to verify live multi-step updates.
	startX := b.X + 80
	startY := b.Y + 10
	midX := b.X + 100
	midY := b.Y + 30
	endX := b.X + 120
	endY := b.Y + 50

	tt.Press(startX, startY)
	tt.Move(midX, midY)
	tt.Move(endX, endY)
	tt.Release(endX, endY)

	sels := tab.st.Selections()
	if len(sels) < 2 {
		t.Fatalf("column mode mouse drag produced %d selections; want >= 2 (rectangular block)", len(sels))
	}
	// Every selection must stay on a single line and share the same column span.
	firstA := tab.st.Buffer.Pos(sels[0].Start())
	firstE := tab.st.Buffer.Pos(sels[0].End())
	for i, s := range sels {
		pa := tab.st.Buffer.Pos(s.Start())
		pe := tab.st.Buffer.Pos(s.End())
		if pa.Line != pe.Line {
			t.Errorf("sel[%d] crossed lines: %+v -> %+v", i, pa, pe)
		}
		if pa.Col != firstA.Col || pe.Col != firstE.Col {
			t.Errorf("sel[%d] cols [%d..%d] differ from first [%d..%d]", i, pa.Col, pe.Col, firstA.Col, firstE.Col)
		}
	}

	// After releasing the mouse drag, Shift+Down should extend the rectangular block by one more line.
	beforeCount := len(sels)
	tt.Key(ui.Shift, ui.KeyDown)
	if after := len(tab.st.Selections()); after != beforeCount+1 {
		t.Fatalf("Shift+Down after mouse column drag: len(sels) = %d; want %d", after, beforeCount+1)
	}

	// Verify line mode mouse drag produces a single normal linear selection.
	w.set.EditorSelectionMode = "line"
	tt.Frame()
	tt.Press(startX, startY)
	tt.Move(endX, endY)
	tt.Release(endX, endY)
	lineSels := tab.st.Selections()
	if len(lineSels) != 1 {
		t.Fatalf("line mode mouse drag produced %d selections; want 1", len(lineSels))
	}
	if !strings.Contains(tab.st.SelectedText(), "\n") {
		t.Fatalf("line mode mouse drag should span lines linearly, got %q", tab.st.SelectedText())
	}
}
