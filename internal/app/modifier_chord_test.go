package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/keymap"
	"github.com/Licoy/huncrow/locales"
)

func TestModifierChordEditorRepeat(t *testing.T) {
	for _, test := range []struct {
		goos string
		mod  ui.Modifiers
		code ui.KeyCode
	}{
		{"darwin", ui.Alt, ui.CodeAltLeft},
		{"linux", ui.Ctrl, ui.CodeControlRight},
	} {
		t.Run(test.goos, func(t *testing.T) {
			w, tab := makeColumnTestWorkbench("zero\none\ntwo\nthree\nfour\nfive", "line")
			w.goos, w.set.WorkbenchKeymap = test.goos, string(keymap.PresetJetBrains)
			w.rebuildKeymap()
			tt := ui.NewTester(w.View, 900, 600)
			tt.ClickAt(tab.editorBounds.X+115, tab.editorBounds.Y+20)
			st := tab.st
			st.GoTo(editor.Pos{Line: 2, Col: 1})
			tt.CodeDown(test.mod, test.code)
			tt.Advance(40 * time.Millisecond)
			tt.CodeUp(0, test.code)
			if w.modifierChord.prefix.Mods != keymapMods(test.mod) {
				t.Fatalf("tap did not arm sequence: %+v", w.modifierChord)
			}
			tt.CodeDown(test.mod, test.code)
			tt.Key(test.mod, ui.KeyDown)
			tt.Advance(keymap.DoubleShiftDefaultWindow + time.Millisecond)
			tt.Key(test.mod, ui.KeyDown)
			var lines []int
			for _, sel := range st.Selections() {
				lines = append(lines, st.Buffer.Pos(sel.Head).Line)
			}
			if !slices.Equal(lines, []int{2, 3, 4}) {
				t.Fatalf("hold and repeat cloned carets on lines %v", lines)
			}
			tt.Key(test.mod, ui.KeyUp)
			// MyGo reverses the latest clone when the opposite action runs.
			if count := len(st.Selections()); count != 2 {
				t.Fatalf("opposite bound key did not run while held, got %d carets", count)
			}
			tt.CodeUp(0, test.code)
			if w.modifierChord.prefix.Mods != 0 {
				t.Fatal("release did not clear sequence")
			}
			st.GoTo(editor.Pos{Line: 2, Col: 1})
			tt.CodeDown(test.mod, test.code)
			tt.Key(test.mod, ui.KeyDown)
			tt.CodeUp(0, test.code)
			if count := len(st.Selections()); count != 1 {
				t.Fatalf("without another tap there should be one caret, got %d", count)
			}
		})
	}
}

func TestModifierChordFallback(t *testing.T) {
	for _, mode := range []string{"timeout", "nonmatching key", "no binding", "terminal focus"} {
		t.Run(mode, func(t *testing.T) {
			w, tab := makeColumnTestWorkbench("first\nsecond\nthird", "line")
			w.goos = "darwin"
			if mode != "no binding" {
				w.set.WorkbenchKeymap = string(keymap.PresetJetBrains)
			}
			w.rebuildKeymap()
			tt := ui.NewTester(w.View, 900, 600)
			tt.ClickAt(tab.editorBounds.X+115, tab.editorBounds.Y+10)
			st := tab.st
			st.Select(0, 0)
			tt.CodeDown(ui.Alt, ui.CodeAltLeft)
			tt.CodeUp(0, ui.CodeAltLeft)
			switch mode {
			case "timeout":
				tt.Advance(keymap.DoubleShiftDefaultWindow + time.Millisecond)
			case "nonmatching key":
				tt.Key(0, ui.KeyRight)
				if st.Cursor() != 1 {
					t.Fatal("unmatched Right did not reach the native editor")
				}
			case "no binding":
				if w.modifierChord.prefix.Mods != 0 {
					t.Fatal("a modifier without a bound sequence armed a prefix")
				}
			case "terminal focus":
				w.termHasFocus = true
				if w.editorModifierChord(tab, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyDown, Mods: ui.Alt}) {
					t.Fatal("terminal focus triggered an editor sequence")
				}
				w.termHasFocus = false
			}
			tt.CodeDown(ui.Alt, ui.CodeAltLeft)
			tt.Key(ui.Alt, ui.KeyDown)
			if count := len(st.Selections()); count != 1 {
				t.Fatalf("inactive prefix cloned %d carets", count)
			}
		})
	}
}

func TestModifierChordCustomMeta(t *testing.T) {
	w, tab := makeColumnTestWorkbench("first\nsecond\nthird", "line")
	w.goos = "darwin"
	w.keys = keymap.New(w.goos, nil, []keymap.Binding{{
		Action: "editor.addCursorBelow",
		Keys:   "meta meta+shift+down",
		When:   "editorFocus",
	}})
	tt := ui.NewTester(w.View, 900, 600)
	tt.ClickAt(tab.editorBounds.X+115, tab.editorBounds.Y+10)
	tab.st.Select(0, 0)
	tt.CodeDown(ui.Super, ui.CodeSuperRight)
	tt.CodeUp(0, ui.CodeSuperRight)
	tt.CodeDown(ui.Super, ui.CodeSuperRight)
	tt.CodeDown(ui.Super|ui.Shift, ui.CodeShiftLeft)
	tt.Key(ui.Super|ui.Shift, ui.KeyDown)
	if count := len(tab.st.Selections()); count != 2 {
		t.Fatalf("custom Command prefix yielded %d carets", count)
	}
}

func TestToggleColumnSelectionAction(t *testing.T) {
	w, _ := makeColumnTestWorkbench("first", "line")
	w.goos, w.set.WorkbenchKeymap = "darwin", string(keymap.PresetJetBrains)
	w.rebuildKeymap()
	if actionName(actionToggleColumnSelection) != locales.ActionEditorToggleColumnSelection() {
		t.Fatal("column selection has no localized name")
	}
	w.run(actionToggleColumnSelection)
	if w.set.EditorSelectionMode != "column" {
		t.Fatal("action did not enter column selection mode")
	}
	custom, _ := w.toggleColumnSelectionMenuEntry()
	native := w.toggleColumnSelectionNativeItem()
	if !custom.Checked || custom.Shortcut != w.shortcut(actionToggleColumnSelection).Text ||
		!native.Checked || native.Accelerator != w.nativeMenuAccel(actionToggleColumnSelection) || native.Accelerator == "" {
		t.Fatalf("column selection menus do not reflect the action: %+v, %+v", custom, native)
	}
	w.run(actionToggleColumnSelection)
	if w.set.EditorSelectionMode != "line" {
		t.Fatal("action did not return to line selection mode")
	}
}
