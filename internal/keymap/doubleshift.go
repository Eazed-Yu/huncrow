package keymap

import "time"

// DoubleShiftDefaultWindow is the default maximum time between two Shift releases.
const DoubleShiftDefaultWindow = 400 * time.Millisecond

// DoubleShiftMaxHold is the default maximum time between pressing and releasing Shift.
const DoubleShiftMaxHold = 350 * time.Millisecond

// DoubleShift detects pairs of consecutive Shift taps. Its zero value is ready
// to use, and it must only be used from a single goroutine.
type DoubleShift struct {
	Window  time.Duration // Maximum time between releases. Zero uses DoubleShiftDefaultWindow.
	MaxHold time.Duration // Maximum time Shift may be held. Zero uses DoubleShiftMaxHold.

	downAt time.Time
	tapAt  time.Time
	down   bool
	tapped bool
}

// ShiftDown records a Shift press for either side of the keyboard. Set repeat
// for an auto-repeated event and otherMods when a modifier other than Shift
// is held. A repeat, another modifier, or an overlapping press cancels the
// sequence.
func (d *DoubleShift) ShiftDown(now time.Time, repeat bool, otherMods bool) {
	if repeat || otherMods || d.down {
		d.Cancel()
		return
	}
	d.downAt = now
	d.down = true
}

// ShiftUp records a Shift release and cancels the sequence if otherMods
// indicates that a modifier other than Shift is held. On a completed pair,
// ShiftUp consumes both taps and returns true.
func (d *DoubleShift) ShiftUp(now time.Time, otherMods bool) bool {
	if otherMods {
		d.Cancel()
		return false
	}
	if !d.down {
		return false
	}
	d.down = false

	maxHold := d.MaxHold
	if maxHold == 0 {
		maxHold = DoubleShiftMaxHold
	}
	if held := now.Sub(d.downAt); held < 0 || held > maxHold {
		d.Cancel()
		return false
	}

	window := d.Window
	if window == 0 {
		window = DoubleShiftDefaultWindow
	}
	if gap := now.Sub(d.tapAt); d.tapped && gap >= 0 && gap <= window {
		d.Cancel()
		return true
	}
	d.tapAt = now
	d.tapped = true
	return false
}

// Cancel discards the active press and any tap waiting for a match. Call it
// on a non-Shift key press, text input, a pointer press, or focus loss.
func (d *DoubleShift) Cancel() {
	d.down = false
	d.tapped = false
}
