package keymap

import (
	"testing"
	"time"
)

func TestDoubleShiftPairsTaps(t *testing.T) {
	var shift DoubleShift
	// Callers send left and right Shift through the same API. Alternate sides
	// in order: left, right, left, right.
	for i, want := range []bool{false, true, false, true} {
		down := time.Time{}.Add(time.Duration(i) * 100 * time.Millisecond)
		checkShiftTap(t, &shift, down, down.Add(30*time.Millisecond), want)
	}
}

func TestDoubleShiftLimits(t *testing.T) {
	for _, tt := range []struct {
		name    string
		shift   DoubleShift
		window  time.Duration
		maxHold time.Duration
	}{
		{"defaults", DoubleShift{}, 400 * time.Millisecond, 350 * time.Millisecond},
		{"custom", DoubleShift{Window: 600 * time.Millisecond, MaxHold: 50 * time.Millisecond}, 600 * time.Millisecond, 50 * time.Millisecond},
	} {
		t.Run(tt.name, func(t *testing.T) {
			shift := tt.shift
			start := time.Unix(0, 0)
			const shortHold = 10 * time.Millisecond

			firstUp := start.Add(tt.maxHold)
			secondUp := firstUp.Add(tt.window)
			checkShiftTap(t, &shift, start, firstUp, false)
			checkShiftTap(t, &shift, secondUp.Add(-shortHold), secondUp, true)

			firstUp = start.Add(shortHold)
			secondUp = firstUp.Add(tt.window + time.Nanosecond)
			checkShiftTap(t, &shift, start, firstUp, false)
			checkShiftTap(t, &shift, secondUp.Add(-tt.maxHold), secondUp, false)
			checkShiftTap(t, &shift, secondUp.Add(shortHold), secondUp.Add(2*shortHold), true)

			secondUp = firstUp.Add(tt.maxHold + 2*time.Nanosecond)
			checkShiftTap(t, &shift, start, firstUp, false)
			checkShiftTap(t, &shift, firstUp.Add(time.Nanosecond), secondUp, false)
			checkShiftTap(t, &shift, secondUp.Add(shortHold), secondUp.Add(2*shortHold), false)
		})
	}
}

func TestDoubleShiftInterruptions(t *testing.T) {
	for _, tt := range []struct {
		name      string
		interrupt func(*DoubleShift, time.Time) bool
	}{
		{"repeat", func(shift *DoubleShift, at time.Time) bool {
			shift.ShiftDown(at, false, false)
			shift.ShiftDown(at.Add(time.Millisecond), true, false)
			return shift.ShiftUp(at.Add(2*time.Millisecond), false)
		}},
		{"overlapping presses", func(shift *DoubleShift, at time.Time) bool {
			shift.ShiftDown(at, false, false)
			shift.ShiftDown(at.Add(time.Millisecond), false, false)
			return shift.ShiftUp(at.Add(2*time.Millisecond), false) ||
				shift.ShiftUp(at.Add(3*time.Millisecond), false)
		}},
		{"other modifiers on press", func(shift *DoubleShift, at time.Time) bool {
			shift.ShiftDown(at, false, true)
			return shift.ShiftUp(at.Add(time.Millisecond), false)
		}},
		{"other modifiers on release", func(shift *DoubleShift, at time.Time) bool {
			shift.ShiftDown(at, false, false)
			return shift.ShiftUp(at.Add(time.Millisecond), true)
		}},
		{"cancel pending tap on focus loss", func(shift *DoubleShift, _ time.Time) bool {
			shift.Cancel()
			return false
		}},
		{"cancel active press on Shift+A or Shift+click", func(shift *DoubleShift, at time.Time) bool {
			shift.ShiftDown(at, false, false)
			shift.Cancel()
			return shift.ShiftUp(at.Add(time.Millisecond), false)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var shift DoubleShift
			start := time.Unix(0, 0)
			checkShiftTap(t, &shift, start, start.Add(10*time.Millisecond), false)
			if tt.interrupt(&shift, start.Add(20*time.Millisecond)) {
				t.Fatal("interruption completed a pair")
			}
			checkShiftTap(t, &shift, start.Add(100*time.Millisecond), start.Add(110*time.Millisecond), false)
			checkShiftTap(t, &shift, start.Add(200*time.Millisecond), start.Add(210*time.Millisecond), true)
		})
	}
}

func TestDoubleShiftIgnoresUnpairedRelease(t *testing.T) {
	var shift DoubleShift
	start := time.Time{}
	if shift.ShiftUp(start, false) {
		t.Fatal("release with no press completed a pair")
	}
	checkShiftTap(t, &shift, start, start, false)
	if shift.ShiftUp(start.Add(20*time.Millisecond), false) {
		t.Fatal("second release with no press completed a pair")
	}
	checkShiftTap(t, &shift, start.Add(30*time.Millisecond), start.Add(40*time.Millisecond), true)
}

func checkShiftTap(t *testing.T, shift *DoubleShift, down, up time.Time, want bool) {
	t.Helper()
	shift.ShiftDown(down, false, false)
	if got := shift.ShiftUp(up, false); got != want {
		t.Errorf("tap from %v to %v = %v, want %v", down, up, got, want)
	}
}
