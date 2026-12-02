package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/locales"
)

func TestUpdateSettingsCategory(t *testing.T) {
	for _, key := range []string{"update.autoCheck", "update.checkInterval"} {
		if got := categoryOf(key); got != catUpdate {
			t.Errorf("categoryOf(%q) = %v, want %v", key, got, catUpdate)
		}
	}
	if catUpdate != catKeys+1 || catAbout != catUpdate+1 || catCount != catAbout+1 {
		t.Errorf("settings category order: keys=%d, updates=%d, about=%d, count=%d", catKeys, catUpdate, catAbout, catCount)
	}
}

func TestUpdateSettingsControls(t *testing.T) {
	const version = "1.2.3"
	u := &fakeUpdates{}
	w := New(Options{AppVersion: version, Updates: u, SkipOnboarding: true})
	t.Cleanup(w.shutdown)
	w.page.cat = catUpdate
	w.openSettingsPage()
	tt := ui.NewTester(w.View, 1000, 720)
	tt.Frame()
	for _, text := range []string{locales.SettingsUpdateCurrentVersion(version), locales.SettingsUpdateNotChecked(), locales.SettingsUpdateUnsupported()} {
		if _, ok := tt.Find(text); !ok {
			t.Errorf("missing update status %q", text)
		}
	}

	interval := locales.SettingUpdateCheckInterval()
	if a, ok := tt.AccessByRole(ui.RolePopUpButton, interval); !ok || a.Disabled {
		t.Fatal("interval select is unavailable with automatic checks on")
	}
	autoCheck, ok := tt.AccessByRole(ui.RoleSwitch, locales.SettingUpdateAutoCheck())
	if !ok || !autoCheck.Checked {
		t.Fatal("automatic checks switch is missing or off")
	}
	b := autoCheck.Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	if a, ok := tt.AccessByRole(ui.RolePopUpButton, interval); !ok || !a.Disabled {
		t.Error("interval select should be disabled with automatic checks off")
	}
	if err := tt.Click(locales.SettingsUpdateCheckNow()); err != nil {
		t.Fatal(err)
	}
	if u.checks != 1 {
		t.Errorf("manual checks = %d, want 1", u.checks)
	}

	w.watchUpdates(tt.Frame)
	u.lastCheck = time.Now().AddDate(0, -2, 0)
	u.version = "2.3.4"
	u.change()
	for _, text := range []string{
		locales.SettingsUpdateLastCheck(u.lastCheck.Format(time.DateOnly)),
		locales.UpdateVersionAvailable(u.version),
	} {
		if _, ok := tt.Find(text); !ok {
			t.Errorf("missing refreshed update status %q", text)
		}
	}
}

func TestAboutSettingsLinks(t *testing.T) {
	w := New(Options{AppVersion: "1.2.3", SkipOnboarding: true})
	t.Cleanup(w.shutdown)
	w.openSettingsPage()
	tt := ui.NewTester(w.View, 1000, 720)
	tt.Frame()
	if err := tt.Click(locales.SettingsCatAbout()); err != nil {
		t.Fatal(err)
	}
	for _, link := range []struct{ label, url string }{
		{menuActionGitHubRepo(), huncrowRepoURL},
		{locales.SettingsReportIssue(), huncrowIssuesURL},
		{locales.SettingsLicense(), huncrowLicenseURL},
	} {
		if _, ok := tt.AccessByRole(ui.RoleLink, link.label); !ok {
			t.Fatalf("missing accessible link %q", link.label)
		}
		if err := tt.Click(link.label); err != nil {
			t.Fatal(err)
		}
		if urls := tt.OpenedURLs(); !slices.Contains(urls, link.url) {
			t.Errorf("opened URLs = %v, want %q", urls, link.url)
		}
	}
}

func TestSettingsFilterIncludesAboutAndUpdates(t *testing.T) {
	const version = "1.2.3"
	w := New(Options{AppVersion: version, SkipOnboarding: true})
	t.Cleanup(w.shutdown)
	w.page.cat = catEditor
	w.openSettingsPage()
	tt := ui.NewTester(w.View, 1000, 720)
	for _, filter := range []string{locales.AppName(), version, menuActionGitHubRepo(), locales.SettingsReportIssue()} {
		w.page.filter = filter
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleLink, locales.SettingsReportIssue()); !ok {
			t.Errorf("filter %q did not show About", filter)
		}
	}

	w.page.filter = "update."
	tt.Frame()
	for _, key := range []string{"update.autoCheck", "update.checkInterval"} {
		if _, ok := tt.Find(key); !ok {
			t.Errorf("filter %q did not show %q", w.page.filter, key)
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleLink, locales.SettingsReportIssue()); ok {
		t.Errorf("filter %q unexpectedly showed About", w.page.filter)
	}
}
