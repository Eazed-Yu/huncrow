package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	// doubleShiftMaxInterval is the maximum elapsed time between two clean
	// Shift taps to open file search.
	doubleShiftMaxInterval = 400 * time.Millisecond
	// doubleShiftMaxHold is the maximum duration a single Shift press may be
	// held and still count as a tap.
	doubleShiftMaxHold = 350 * time.Millisecond
)

// doubleShiftState tracks consecutive clean Shift taps to open quick file
// search. Its state machine mirrors keymap.DoubleShift so it can be aliased or
// swapped directly after merge.
type doubleShiftState struct {
	down      bool
	downAt    time.Time
	dirty     bool
	lastTapAt time.Time
	lastMods  ui.Modifiers
}

// shiftDown records a Shift key press at now. repeat reports OS key-repeat;
// otherMods reports whether any non-Shift modifier is held.
func (d *doubleShiftState) shiftDown(now time.Time, repeat, otherMods bool) {
	if now.IsZero() {
		now = time.Now()
	}
	if otherMods {
		d.cancel()
		return
	}
	if repeat {
		if !d.down {
			d.cancel()
		}
		return
	}
	if d.down {
		// Another Shift key went down while one was already held (e.g.
		// Left Shift + Right Shift overlap): not a clean tap.
		d.dirty = true
		d.lastTapAt = time.Time{}
		return
	}
	d.down = true
	d.downAt = now
	d.dirty = false
}

// shiftUp records a Shift key release at now and reports whether a double-Shift
// gesture completed. otherMods reports whether any non-Shift modifier is held.
func (d *doubleShiftState) shiftUp(now time.Time, otherMods bool) bool {
	if now.IsZero() {
		now = time.Now()
	}
	if otherMods || !d.down || d.dirty {
		d.cancel()
		return false
	}
	hold := now.Sub(d.downAt)
	d.down = false
	d.downAt = time.Time{}
	if hold < 0 || hold > doubleShiftMaxHold {
		d.lastTapAt = time.Time{}
		return false
	}
	if !d.lastTapAt.IsZero() {
		gap := now.Sub(d.lastTapAt)
		if gap >= 0 && gap <= doubleShiftMaxInterval {
			d.lastTapAt = time.Time{}
			return true
		}
	}
	d.lastTapAt = now
	return false
}

// cancel aborts any in-progress tap or pending first tap.
func (d *doubleShiftState) cancel() {
	d.down = false
	d.downAt = time.Time{}
	d.dirty = false
	d.lastTapAt = time.Time{}
}

func isShiftCode(code ui.KeyCode) bool {
	return code == ui.CodeShiftLeft || code == ui.CodeShiftRight
}

// hasModalDialog reports whether a modal dialog is currently open.
func (w *Workbench) hasModalDialog() bool {
	return w.confirm != nil || w.ask != nil || w.lsp.installDialog != nil
}

// hasModalOrOverlay reports whether any modal dialog or non-modal overlay is open.
func (w *Workbench) hasModalOrOverlay() bool {
	return w.hasModalDialog() ||
		w.omni.open ||
		w.menu.ctx ||
		w.menu.id != "" ||
		w.branches.open ||
		w.projects.open ||
		w.lsp.defPicker.open
}

// observeWindowInput observes keyboard and pointer events bubbling within the
// workbench root to detect clean double-Shift taps.
func (w *Workbench) observeWindowInput(ev ui.InputEvent) {
	if w.hasModalDialog() || w.omni.open {
		w.doubleShift.cancel()
		w.doubleShift.lastMods = ev.Mods
		return
	}
	switch ev.Kind {
	case ui.InputKeyDown:
		w.doubleShift.lastMods = ev.Mods
		if isShiftCode(ev.Code) {
			w.doubleShift.shiftDown(ev.Time, ev.Repeat, ev.Mods&^ui.Shift != 0)
		} else {
			w.doubleShift.cancel()
		}
	case ui.InputKeyUp:
		w.doubleShift.lastMods = ev.Mods
		if isShiftCode(ev.Code) {
			if w.doubleShift.shiftUp(ev.Time, ev.Mods&^ui.Shift != 0) {
				w.openOmni("")
			}
		}
	case ui.InputText, ui.InputCompose, ui.InputPointerDown:
		w.doubleShift.cancel()
	}
}

// syncDoubleShiftMods is a secondary safety net for modifier-only transitions
// when no element inside rootHandle had focus yet. While rootHandle has focus
// within it, observeWindowInput handles raw Shift events directly and this
// method only keeps lastMods synchronized so there is zero double-counting.
func (w *Workbench) syncDoubleShiftMods(c *ui.Context) {
	mods := c.Modifiers()
	if w.hasModalOrOverlay() {
		w.doubleShift.cancel()
		w.doubleShift.lastMods = mods
		return
	}
	if w.rootHandle.FocusWithin(c) {
		w.doubleShift.lastMods = mods
		return
	}
	prev := w.doubleShift.lastMods
	w.doubleShift.lastMods = mods
	if mods == prev {
		return
	}
	now := c.Now()
	otherMods := mods&^ui.Shift != 0
	prevShift := prev&ui.Shift != 0
	curShift := mods&ui.Shift != 0
	switch {
	case otherMods:
		w.doubleShift.cancel()
	case !prevShift && curShift:
		w.doubleShift.shiftDown(now, false, false)
	case prevShift && !curShift:
		if w.doubleShift.shiftUp(now, false) {
			w.openOmni("")
		}
	}
}
