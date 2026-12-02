package keymap

import "time"

// ModifierTap detects a clean press and release of one modifier within MaxHold,
// with no other key or modifier in between. Its zero value is ready to use.
// It must be used from a single goroutine.
type ModifierTap struct {
	MaxHold time.Duration // Zero uses DoubleShiftMaxHold.

	mod    Mods
	downAt time.Time
}

// Down records a modifier press. mod is the single modifier pressed, held
// contains all modifiers held after the press including mod, and repeat
// reports an OS key repeat.
func (t *ModifierTap) Down(now time.Time, mod, held Mods, repeat bool) {
	if repeat || held != mod || t.mod != 0 || !isSingleModifier(mod) {
		t.Cancel()
		return
	}
	t.mod, t.downAt = mod, now
}

// Up records a modifier release and reports the modifier if it was a clean tap.
func (t *ModifierTap) Up(now time.Time, mod Mods) (Mods, bool) {
	pressed, downAt := t.mod, t.downAt
	t.Cancel()
	if pressed == 0 || pressed != mod {
		return 0, false
	}
	maxHold := t.MaxHold
	if maxHold == 0 {
		maxHold = DoubleShiftMaxHold
	}
	if held := now.Sub(downAt); held < 0 || held > maxHold {
		return 0, false
	}
	return mod, true
}

// Other records a non-modifier key press and cancels any tap in progress.
func (t *ModifierTap) Other() { t.Cancel() }

// Cancel resets the detector.
func (t *ModifierTap) Cancel() {
	t.mod, t.downAt = 0, time.Time{}
}
