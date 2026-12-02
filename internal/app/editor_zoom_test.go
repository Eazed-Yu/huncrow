package app

import (
	"math"
	"testing"

	"github.com/Licoy/huncrow/internal/settings"
	"github.com/egoist/mygo/ui"
)

func TestWheelZoomSteps(t *testing.T) {
	var z wheelZoom
	if n := z.steps(ui.InputEvent{Kind: ui.InputScroll, DY: -120}); n != 1 {
		t.Fatalf("notch up = %d, want 1", n)
	}
	if n := z.steps(ui.InputEvent{Kind: ui.InputScroll, DY: 40}); n != -1 {
		t.Fatalf("notch down = %d, want -1", n)
	}
	for i, want := range []int{0, 0, 1, 0} {
		if n := z.steps(ui.InputEvent{Kind: ui.InputScroll, DY: -15, Precise: true}); n != want {
			t.Fatalf("precise move %d = %d, want %d", i, n, want)
		}
	}
	if n := z.steps(ui.InputEvent{Kind: ui.InputScroll, DY: -400, Precise: true, Momentum: true}); n != 0 {
		t.Fatalf("momentum = %d, want 0", n)
	}
	z = wheelZoom{}
	if n := z.steps(ui.InputEvent{Kind: ui.InputZoom, Scale: float32(math.Exp(2 * wheelZoomNotch))}); n != 2 {
		t.Fatalf("zoom in two notches = %d, want 2", n)
	}
	if n := z.steps(ui.InputEvent{Kind: ui.InputZoom, Scale: float32(math.Exp(-wheelZoomNotch * 1.01))}); n != -1 {
		t.Fatalf("zoom out a notch = %d, want -1", n)
	}
}

func TestEditorWheelZoom(t *testing.T) {
	for _, goos := range []string{"darwin", "windows"} {
		t.Run(goos, func(t *testing.T) {
			w := newTestWorkbench(t, goos)
			mod := modFor(goos)
			w.set.EditorFontSize, w.applied.EditorFontSize = 13, 13
			up := ui.InputEvent{Kind: ui.InputScroll, DY: -40, Mods: mod}
			down := ui.InputEvent{Kind: ui.InputScroll, DY: 40, Mods: mod}

			if !w.editorWheelZoom(up) || w.set.EditorFontSize != 14 || w.applied.EditorFontSize != 14 {
				t.Fatalf("Mod+wheel up: size %v, applied %v, want 14", w.set.EditorFontSize, w.applied.EditorFontSize)
			}
			if !w.editorWheelZoom(down) || !w.editorWheelZoom(down) || w.set.EditorFontSize != 12 {
				t.Fatalf("Mod+wheel down twice: size %v, want 12", w.set.EditorFontSize)
			}
			for _, ev := range []ui.InputEvent{
				{Kind: ui.InputScroll, DY: -40},
				{Kind: ui.InputScroll, DY: -40, Mods: mod | ui.Shift},
				{Kind: ui.InputScroll, DY: -40, Mods: ui.Alt},
				{Kind: ui.InputKeyDown, Key: ui.KeyEqual, Mods: mod},
			} {
				if w.editorWheelZoom(ev) || w.set.EditorFontSize != 12 {
					t.Fatalf("%+v took the input or changed the size to %v", ev, w.set.EditorFontSize)
				}
			}

			w.set.EditorFontSize = settings.MaxFontSize
			if !w.editorWheelZoom(up) || w.set.EditorFontSize != settings.MaxFontSize {
				t.Fatalf("past the largest size: %v, want the scroll taken at %v", w.set.EditorFontSize, settings.MaxFontSize)
			}

			w.set.EditorMouseWheelZoom = false
			w.commitSettings()
			if w.editorWheelZoom(down) || w.set.EditorFontSize != settings.MaxFontSize {
				t.Fatalf("disabled: took the scroll or changed the size to %v", w.set.EditorFontSize)
			}
		})
	}
}
