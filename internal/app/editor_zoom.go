package app

import (
	"math"

	"github.com/Licoy/huncrow/internal/settings"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/egoist/mygo/ui"
)

// wheelZoomLine is how far, in DIPs, a touchpad scrolls with Mod held to
// change the editor's font size by a point: a mouse wheel's line.
const wheelZoomLine = 40

// wheelZoomNotch is the log of what Windows zooms by for a notch's worth of
// a touchpad's scrolling with Ctrl held, which it reports as a pinch.
var wheelZoomNotch = math.Ln2 / 3

// wheelZoom gathers the editor's Mod+wheel scrolling into whole points of
// font size. Only the UI goroutine uses it.
type wheelZoom struct{ acc float64 }

// steps adds ev and is the points the font grows by, negative to shrink.
// A mouse wheel's notch is a point; a touchpad's smaller moves add up.
func (z *wheelZoom) steps(ev ui.InputEvent) int {
	switch {
	case ev.Kind == ui.InputScroll && ev.Momentum:
		// A fling goes on after the fingers leave: the size stays.
		return 0
	case ev.Kind == ui.InputZoom && ev.Scale > 0:
		z.acc += math.Log(float64(ev.Scale)) / wheelZoomNotch
	case ev.Kind == ui.InputScroll && ev.Precise:
		z.acc -= float64(ev.DY) / wheelZoomLine
	case ev.Kind == ui.InputScroll && ev.DY != 0:
		z.acc = 0
		if ev.DY < 0 {
			return 1
		}
		return -1
	default:
		return 0
	}
	// Scale comes as a float32: a notch may add up to a hair under a point.
	n := math.Trunc(z.acc + math.Copysign(1e-4, z.acc))
	z.acc -= n
	return int(n)
}

// editorWheelZoom changes editor.fontSize as the wheel scrolls, or a
// touchpad pinches, with Mod held over an editor: up grows the text, down
// shrinks it. It takes all such input, even past the font size's bounds,
// so the editor does not scroll instead.
func (w *Workbench) editorWheelZoom(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputScroll && ev.Kind != ui.InputZoom {
		return false
	}
	mod := ui.Ctrl
	if w.goos == "darwin" {
		mod = ui.Super
	}
	if ev.Mods != mod || !w.set.EditorMouseWheelZoom {
		return false
	}
	n := w.wheelZoom.steps(ev)
	if n == 0 {
		return true
	}
	size := w.set.EditorFontSize
	if size <= 0 {
		size = theme.FontCode
	}
	w.set.EditorFontSize = settings.StepFontSize(size, n)
	w.commitSettings()
	return true
}
