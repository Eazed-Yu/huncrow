package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"github.com/Licoy/huncrow/locales"
)

type fakeUpdates struct {
	enabled   bool
	version   string
	checks    int
	autoCheck []bool
	lastCheck time.Time
	change    func()
}

func (u *fakeUpdates) Enabled() bool     { return u.enabled }
func (u *fakeUpdates) Check()            { u.checks++ }
func (u *fakeUpdates) Available() string { return u.version }
func (u *fakeUpdates) LastCheck() time.Time {
	return u.lastCheck
}
func (u *fakeUpdates) SetAutomaticChecks(on bool) {
	u.autoCheck = append(u.autoCheck, on)
}
func (u *fakeUpdates) OnChange(fn func()) func() {
	u.change = fn
	return func() { u.change = nil }
}

func TestUpdateButtonStateAndSubscription(t *testing.T) {
	u := &fakeUpdates{}
	w := New(Options{Updates: u})
	t.Cleanup(w.shutdown)
	invalidations := 0
	w.watchUpdates(func() { invalidations++ })

	for _, tc := range []struct {
		enabled bool
		version string
		label   string
		dot     bool
	}{
		{false, "", menuActionCheckUpdates(), false},
		{true, "1.2.3", locales.UpdateVersionAvailable("1.2.3"), true},
		{true, "", menuActionCheckUpdates(), false},
	} {
		u.enabled, u.version = tc.enabled, tc.version
		u.change()
		button := w.updateButton()
		if button.Label != tc.label || button.Dot != tc.dot || button.Disabled {
			t.Errorf("update button for enabled=%t version=%q: label=%q dot=%t disabled=%t",
				tc.enabled, tc.version, button.Label, button.Dot, button.Disabled)
		}
	}
	if invalidations != 3 {
		t.Errorf("redraw requests = %d; want 3", invalidations)
	}
	w.shutdown()
	if u.change != nil {
		t.Error("shutdown left the updater subscribed")
	}
}

func TestUpdateActionEntrypoints(t *testing.T) {
	u := &fakeUpdates{}
	w := New(Options{Updates: u})
	t.Cleanup(w.shutdown)
	label := menuActionCheckUpdates()
	for _, items := range [][]*mygo.MenuItem{w.nativeAppMenuItems(), w.nativeHelpMenuItems()} {
		it := findNativeItem(items, label)
		if it == nil || it.Disabled {
			t.Fatal("update action missing or disabled in native menu")
		}
		it.Click(it, nil)
	}
	entry, ok := findMenuEntry(w.appHelpMenuEntries(), label)
	if !ok || entry.Disabled {
		t.Fatal("update action missing or disabled in custom menu")
	}
	entry.Do()
	items := w.commandItems(label)
	if len(items) != 1 || items[0].title != label || items[0].disabled {
		t.Fatalf("update command not available: %+v", items)
	}
	items[0].run(false)
	if u.checks != 4 {
		t.Errorf("update checks = %d; want 4", u.checks)
	}
}

func TestNilUpdates(t *testing.T) {
	w := New(Options{})
	t.Cleanup(w.shutdown)
	w.watchUpdates(func() { t.Error("redraw requested without an updater") })
	w.run(actionCheckUpdates)
	if b := w.updateButton(); !b.Disabled || b.Dot {
		t.Errorf("update button without updater: disabled=%t dot=%t", b.Disabled, b.Dot)
	}
}

func TestSettingsSyncAutomaticUpdates(t *testing.T) {
	u := &fakeUpdates{}
	w := New(Options{Updates: u})
	t.Cleanup(w.shutdown)

	w.set.UpdateCheckInterval = "1h"
	w.commitSettings()
	w.set.EditorLineNumbers = !w.set.EditorLineNumbers
	w.commitSettings()
	if len(u.autoCheck) != 0 {
		t.Fatalf("unrelated settings toggled automatic updates: %v", u.autoCheck)
	}

	w.set.UpdateAutoCheck = false
	w.commitSettings()
	// Reapplying the saved settings has no effect.
	w.applySettings(w.set)
	reloaded := w.set
	reloaded.UpdateAutoCheck = true
	w.applySettings(reloaded)
	if want := []bool{false, true}; !slices.Equal(u.autoCheck, want) {
		t.Fatalf("SetAutomaticChecks calls = %v, want %v", u.autoCheck, want)
	}
}
