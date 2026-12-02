package app

import (
	"sort"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/theme"
)

type diffLineDrag struct {
	x, y       float32
	origin     editor.DiffLineRange
	pressed    bool
	checkPress bool
	fromGutter bool
}

func (d *diffLineDrag) selectLines(r editor.DiffLineRange) {
	if d.pressed && !d.fromGutter {
		d.origin, d.fromGutter = r, true
	}
}

// MyGo's diff gutter reports the start of a line selection. Follow the
// pointer over the same side to extend that selection until release.
func (d *diffDoc) trackLineSelection(view ui.Element, invalidate func()) {
	view.ObserveInput(d.observeDiffSelection)
	drag := &d.drag
	x, y, over := view.PointerPosition()
	if drag.pressed && drag.fromGutter && over && d.extendDiffSelection(x, y) {
		invalidate()
	}
}

func (d *diffDoc) resolveDiffSelectionPress() {
	if !d.drag.checkPress {
		return
	}
	d.drag.checkPress = false
	if !d.drag.fromGutter {
		d.st.SetSelectedLines(editor.DiffLineRange{}, false)
	}
}

func (d *diffDoc) observeDiffSelection(ev ui.InputEvent) {
	switch {
	case ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape:
		d.drag = diffLineDrag{}
		d.st.SetSelectedLines(editor.DiffLineRange{}, false)
	case ev.Kind == ui.InputPointerDown && ev.Button == 0:
		d.drag = diffLineDrag{x: ev.X, y: ev.Y, pressed: true, checkPress: true}
	case ev.Kind == ui.InputPointerUp && ev.Button == 0:
		if d.drag.fromGutter && !ev.Canceled {
			d.extendDiffSelection(ev.X, ev.Y)
		}
		d.drag.pressed = false
	}
}

func (d *diffDoc) extendDiffSelection(x, y float32) bool {
	drag, st := &d.drag, d.st
	dx, dy := x-drag.x, y-drag.y
	if dx*dx+dy*dy < theme.Space4*theme.Space4 {
		return false
	}
	r := drag.origin
	lines := st.New.LineCount()
	if r.Side == editor.DiffOld {
		lines = st.Old.LineCount()
	}
	pos := float64(y) + st.ScrollY()
	end := max(0, sort.Search(lines, func(i int) bool { return st.LineTop(r.Side, i) > pos })-1)
	r = editor.DiffLineRange{Side: r.Side, Start: min(r.Start, end), End: max(r.Start, end)}
	if previous, ok := st.SelectedLines(); ok && r == previous {
		return false
	}
	st.SetSelectedLines(r, true)
	return true
}
