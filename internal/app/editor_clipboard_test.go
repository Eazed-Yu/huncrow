package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/locales"
)

func TestEditorPasteChoice(t *testing.T) {
	block := blockClipboard{"X\nY", []string{"X", "Y"}, true}
	for _, test := range []struct {
		name    string
		n       int
		empty   bool
		virtual bool
		text    string
		kind    editorPasteKind
		lines   []string
	}{
		{"external clipboard distributes", 2, false, false, "A\r\nB\r\n", editorPasteDistributed, []string{"A", "B"}},
		{"own multi-selection copy is MyGo's", 2, false, false, block.text, editorPasteDefault, nil},
		{"own copy into padded block distributes", 2, false, true, block.text, editorPasteDistributed, block.lines},
		{"own whole-line copy is MyGo's", 2, true, false, "X\nY\n", editorPasteDefault, nil},
		{"own column block distributes", 2, false, false, block.text, editorPasteDistributed, block.lines},
		{"single caret pastes block", 1, true, false, block.text, editorPasteBlock, block.lines},
		{"clipboard changed", 1, true, false, "A\nB", editorPasteDefault, nil},
		{"selected text", 1, false, false, block.text, editorPasteDefault, nil},
		{"different line count", 3, false, false, block.text, editorPasteDefault, nil},
		{"empty clipboard", 2, true, false, "", editorPasteDefault, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			block := block
			if test.name == "own whole-line copy is MyGo's" {
				block = blockClipboard{"X\nY\n", []string{"X", "Y"}, true}
			}
			if test.name == "own column block distributes" {
				block.native = false
			}
			kind, lines := editorPasteChoice(test.n, test.empty, test.virtual, test.text, block)
			if kind != test.kind || !slices.Equal(lines, test.lines) {
				t.Fatalf("choice = %v, %q; want %v, %q", kind, lines, test.kind, test.lines)
			}
		})
	}
}

func TestEditorBlockClipboardEntries(t *testing.T) {
	for _, entry := range []string{"keyboard", "right-click", "application-menu", "native-role"} {
		for _, cut := range []bool{false, true} {
			name := "copy"
			if cut {
				name = "cut"
			}
			t.Run(entry+"/"+name, func(t *testing.T) {
				w, tab := makeColumnTestWorkbench("ABC\nfull\n\nXYZ\n---\n---", "line")
				st := tab.st
				tt := ui.NewTester(w.View, 900, 600)
				x, y := tab.editorBounds.X+120, tab.editorBounds.Y+10
				tt.ClickAt(x, y)

				run := func(command string, key ui.Key, label string) {
					t.Helper()
					switch entry {
					case "keyboard":
						tt.Key(modFor(w.goos), key)
					case "right-click":
						tt.RightClickAt(x, y)
						if err := tt.Click(label); err != nil {
							t.Fatal(err)
						}
					case "application-menu":
						for _, item := range w.appEditMenuEntries() {
							if item.Label == label && !item.Disabled {
								item.Do()
								return
							}
						}
						t.Fatalf("application menu has no enabled %q item", label)
					case "native-role":
						tt.Command(command)
					}
				}
				st.SetSelections(editor.Selection{Anchor: 11, Head: 13}, editor.Selection{Anchor: 9, Head: 9},
					editor.Selection{Anchor: 5, Head: 5}, editor.Selection{Anchor: 1, Head: 3})
				if cut {
					run("cut", ui.KeyX, locales.EditorMenuCut())
				} else {
					run("copy", ui.KeyC, locales.EditorMenuCopy())
				}
				wantLines := []string{"BC", "full", "", "YZ"}
				if actual := tt.Clipboard(); actual != "BC\nfull\n\nYZ" || w.blockClipboard.text != actual ||
					!slices.Equal(w.blockClipboard.lines, wantLines) {
					t.Fatalf("native clipboard = %q, recorded = %+v", actual, w.blockClipboard)
				}
				if cut && st.Buffer.String() != "A\nX\n---\n---" {
					t.Fatalf("cut result = %q", st.Buffer.String())
				}
				// Paste at EOL of the final line. The block creates three new rows.
				last := st.Buffer.LineCount() - 1
				st.GoTo(editor.Pos{Line: last, Col: 3})
				run("paste", ui.KeyV, locales.EditorMenuPaste())
				if got := st.Buffer.String(); got != map[bool]string{
					false: "ABC\nfull\n\nXYZ\n---\n---BC\n   full\n   \n   YZ",
					true:  "A\nX\n---\n---BC\n   full\n   \n   YZ",
				}[cut] {
					t.Fatalf("block paste = %q", got)
				}
				if caret := st.CursorPos(); caret != (editor.Pos{Line: last + 3, Col: 5}) {
					t.Fatalf("block caret = %+v", caret)
				}
			})
		}
	}
}

func TestEditorClipboardOrdinaryCopyClearsBlock(t *testing.T) {
	w, tab := makeColumnTestWorkbench("x\ny\nz", "line")
	tt := ui.NewTester(w.View, 900, 600)
	tt.ClickAt(tab.editorBounds.X+120, tab.editorBounds.Y+10)
	st := tab.st
	st.SetSelections(editor.Selection{Anchor: 0, Head: 1}, editor.Selection{Anchor: 2, Head: 3})
	tt.Command("copy")
	if len(w.blockClipboard.lines) != 2 {
		t.Fatal("rectangular copy was not remembered")
	}
	st.Select(0, 3)
	tt.Command("copy")
	if tt.Clipboard() != "x\ny" || len(w.blockClipboard.lines) != 0 {
		t.Fatalf("ordinary copy of the same text left stale block metadata: %+v", w.blockClipboard)
	}
	st.Select(5, 5)
	tt.Command("paste")
	if got := st.Buffer.String(); got != "x\ny\nzx\ny" {
		t.Fatalf("native paste = %q", got)
	}
}

func TestEditorDistributedPaste(t *testing.T) {
	for _, mode := range []string{"rectangular", "multiline selections"} {
		t.Run(mode, func(t *testing.T) {
			w, tab := makeColumnTestWorkbench("abcd\nx\n1234\nlast", "column")
			st := tab.st
			tt := ui.NewTester(w.View, 900, 600)
			tt.ClickAt(tab.editorBounds.X+120, tab.editorBounds.Y+10)
			var want string
			var wantCarets []editor.Pos
			if mode == "rectangular" {
				st.GoTo(editor.Pos{Line: 2, Col: 2})
				tt.Key(ui.Shift, ui.KeyRight)
				tt.Key(ui.Shift, ui.KeyUp)
				tt.Key(ui.Shift, ui.KeyUp)
				tt.SetClipboard("Q\r\nLONG\r\nZ\r\n")
				want = "abQd\nx LONG\n12Z4\nlast"
				wantCarets = []editor.Pos{{Line: 0, Col: 3}, {Line: 1, Col: 6}, {Line: 2, Col: 3}}
			} else {
				st.SetSelections(editor.Selection{Anchor: 7, Head: 13}, editor.Selection{Anchor: 1, Head: 6})
				tt.SetClipboard("XY\nQ")
				want = "aXY\nQast"
				wantCarets = []editor.Pos{{Line: 0, Col: 3}, {Line: 1, Col: 1}}
			}
			tt.Command("paste")
			if got := st.Buffer.String(); got != want {
				t.Fatalf("distributed paste = %q, want %q", got, want)
			}
			var carets []editor.Pos
			for _, sel := range st.Selections() {
				if !sel.Empty() {
					t.Fatalf("a selection survived paste: %+v", sel)
				}
				carets = append(carets, st.Buffer.Pos(sel.Head))
			}
			if !slices.Equal(carets, wantCarets) || st.CursorPos() != wantCarets[0] {
				t.Fatalf("carets = %+v, primary = %+v", carets, st.CursorPos())
			}
			st.Buffer.Undo()
			if got := st.Buffer.String(); got != "abcd\nx\n1234\nlast" || st.Buffer.CanUndo() {
				t.Fatalf("one undo = %q, remaining undo = %v", got, st.Buffer.CanUndo())
			}
		})
	}
}

func TestEditorWholeLineCopyPastesAsLines(t *testing.T) {
	w, tab := makeColumnTestWorkbench("a\nb\nc\nd", "line")
	tt := ui.NewTester(w.View, 900, 600)
	tt.ClickAt(tab.editorBounds.X+120, tab.editorBounds.Y+10)
	st := tab.st
	st.SetSelections(editor.Selection{Anchor: 0, Head: 0}, editor.Selection{Anchor: 2, Head: 2})
	tt.Command("copy")
	if tt.Clipboard() != "a\nb\n" {
		t.Fatalf("whole-line copy = %q", tt.Clipboard())
	}
	st.SetSelections(editor.Selection{Anchor: 4, Head: 4}, editor.Selection{Anchor: 6, Head: 6})
	tt.Command("paste")
	if got := st.Buffer.String(); got != "a\nb\na\nc\nb\nd" {
		t.Fatalf("whole-line paste = %q, want lines above each caret", got)
	}
}

func TestEditorColumnCopyAndCutShortLines(t *testing.T) {
	for _, cut := range []bool{false, true} {
		w, tab := makeColumnTestWorkbench("ab中文\na\nabcdef", "column")
		tt := ui.NewTester(w.View, 900, 600)
		tt.ClickAt(tab.editorBounds.X+120, tab.editorBounds.Y+10)
		st := tab.st
		st.GoTo(editor.Pos{Line: 0, Col: 2})
		tt.Key(ui.Shift, ui.KeyDown)
		tt.Key(ui.Shift, ui.KeyDown)
		tt.Key(ui.Shift, ui.KeyRight)
		tt.Key(ui.Shift, ui.KeyRight)
		cmd := "copy"
		if cut {
			cmd = "cut"
		}
		tt.Command(cmd)
		if got := tt.Clipboard(); got != "中\n\ncd" {
			t.Fatalf("%s of a block over a short line = %q, want the short line empty", cmd, got)
		}
		if !slices.Equal(w.blockClipboard.lines, []string{"中", "", "cd"}) {
			t.Fatalf("block lines = %q", w.blockClipboard.lines)
		}
		want := "ab中文\na\nabcdef"
		if cut {
			want = "ab文\na\nabef"
		}
		if got := st.Buffer.String(); got != want {
			t.Fatalf("%s left %q, want %q", cmd, got, want)
		}
	}
}
