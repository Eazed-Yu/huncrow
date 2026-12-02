package keymap

import (
	"testing"
	"time"
)

func TestModifierTapLimits(t *testing.T) {
	for _, tt := range []struct {
		name    string
		maxHold time.Duration
		held    time.Duration
		clean   bool
	}{
		{"default limit", 0, DoubleShiftMaxHold, true},
		{"past default limit", 0, DoubleShiftMaxHold + time.Nanosecond, false},
		{"custom limit", 50 * time.Millisecond, 50 * time.Millisecond, true},
		{"past custom limit", 50 * time.Millisecond, 51 * time.Millisecond, false},
		{"release before press", 0, -time.Nanosecond, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tap := ModifierTap{MaxHold: tt.maxHold}
			start := time.Time{}
			for _, mod := range []Mods{Ctrl, Alt, Shift, Meta} {
				want := Mods(0)
				if tt.clean {
					want = mod
				}
				tap.Down(start, mod, mod, false)
				if got, ok := tap.Up(start.Add(tt.held), mod); got != want || ok != tt.clean {
					t.Errorf("Up(%v) after %s = (%v, %v), want (%v, %v)", mod, tt.held, got, ok, want, tt.clean)
				}
				if got, ok := tap.Up(start, mod); got != 0 || ok {
					t.Errorf("unpaired Up(%v) = (%v, %v), want (0, false)", mod, got, ok)
				}
			}
		})
	}
}

func TestModifierTapInterruptions(t *testing.T) {
	start := time.Unix(0, 0)
	for _, tt := range []struct {
		name      string
		interrupt func(*ModifierTap)
	}{
		{"other key", (*ModifierTap).Other},
		{"cancel", (*ModifierTap).Cancel},
		{"second modifier", func(tap *ModifierTap) {
			tap.Down(start.Add(time.Millisecond), Alt, Ctrl|Alt, false)
		}},
		{"OS repeat", func(tap *ModifierTap) {
			tap.Down(start.Add(time.Millisecond), Ctrl, Ctrl, true)
		}},
		{"overlapping same modifier", func(tap *ModifierTap) {
			tap.Down(start.Add(time.Millisecond), Ctrl, Ctrl, false)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var tap ModifierTap
			for _, mod := range []Mods{Alt, Ctrl} {
				tap.Down(start, Ctrl, Ctrl, false)
				tt.interrupt(&tap)
				if got, ok := tap.Up(start.Add(10*time.Millisecond), mod); got != 0 || ok {
					t.Errorf("interrupted Up(%v) = (%v, %v), want (0, false)", mod, got, ok)
				}
			}
			tap.Down(start.Add(20*time.Millisecond), Alt, Alt, false)
			if got, ok := tap.Up(start.Add(30*time.Millisecond), Alt); got != Alt || !ok {
				t.Errorf("next Up(Alt) = (%v, %v), want (%v, true)", got, ok, Alt)
			}
		})
	}
}

func TestModifierTapRejectsInvalidPress(t *testing.T) {
	start := time.Unix(0, 0)
	for _, tt := range []struct {
		mod, held Mods
		repeat    bool
	}{
		{Ctrl, Ctrl | Alt, false},
		{Ctrl, 0, false},
		{Ctrl, Ctrl, true},
		{0, 0, false},
		{Ctrl | Alt, Ctrl | Alt, false},
		{1 << 7, 1 << 7, false},
	} {
		var tap ModifierTap
		tap.Down(start, tt.mod, tt.held, tt.repeat)
		if got, ok := tap.Up(start.Add(time.Millisecond), tt.mod); got != 0 || ok {
			t.Errorf("Up(%v) after Down(%v, %v, %v) = (%v, %v), want (0, false)", tt.mod, tt.mod, tt.held, tt.repeat, got, ok)
		}
	}
}
