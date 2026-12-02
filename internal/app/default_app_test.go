package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/fileassoc"
	"github.com/Licoy/huncrow/locales"
)

type fakeFileAssoc struct {
	mu          sync.Mutex
	statusCalls int
	makeCalls   int
	lastCtx     context.Context
	lastMakeCtx context.Context
	lastNames   []string
	statusFn    func(ctx context.Context, call int) (fileassoc.Status, error)
	makeFn      func(ctx context.Context, call int, names []string, progress fileassoc.Progress) (fileassoc.Outcome, error)
}

func (f *fakeFileAssoc) Status(ctx context.Context) (fileassoc.Status, error) {
	f.mu.Lock()
	f.statusCalls++
	call := f.statusCalls
	f.lastCtx = ctx
	fn := f.statusFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, call)
	}
	return fileassoc.Status{}, nil
}

func (f *fakeFileAssoc) MakeDefault(ctx context.Context, names []string, progress fileassoc.Progress) (fileassoc.Outcome, error) {
	f.mu.Lock()
	f.makeCalls++
	call := f.makeCalls
	f.lastMakeCtx = ctx
	f.lastNames = slices.Clone(names)
	fn := f.makeFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, call, names, progress)
	}
	return fileassoc.OutcomeApplied, nil
}

func (f *fakeFileAssoc) counts() (statusCalls, makeCalls int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.statusCalls, f.makeCalls
}

func (f *fakeFileAssoc) receivedNames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.lastNames)
}

func waitDefaultAppUpdate(t *testing.T, ch <-chan func()) {
	t.Helper()
	select {
	case fn := <-ch:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for default app async update")
	}
}

func assertNoDefaultAppUpdate(t *testing.T, ch <-chan func()) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal("unexpected async update")
	default:
	}
}

func sampleDefaultAppGroups() []fileassoc.GroupStatus {
	return []fileassoc.GroupStatus{
		{Name: "Go Source File", Ext: []string{"go"}, State: fileassoc.StateAll, Default: 1, Total: 1, Pending: 0},
		{Name: "Python Script", Ext: []string{"py", "pyi", "pyw"}, State: fileassoc.StatePartial, Default: 1, Total: 3, Pending: 2},
		{Name: "Rust Source File", Ext: []string{"rs"}, State: fileassoc.StateNone, Default: 0, Total: 1, Pending: 1},
	}
}

func TestDefaultAppButtonAvailabilityByState(t *testing.T) {
	cases := []struct {
		name     string
		status   fileassoc.Status
		disabled bool
		wantText string
	}{
		{
			name:     "windows_all",
			status:   fileassoc.Status{State: fileassoc.StateAll, Default: 12, Total: 12, Confirm: fileassoc.ConfirmSystemSettings},
			disabled: true,
			wantText: locales.SettingsDefaultAppAll(12),
		},
		{
			name:     "windows_partial",
			status:   fileassoc.Status{State: fileassoc.StatePartial, Default: 4, Total: 12, Confirm: fileassoc.ConfirmSystemSettings},
			disabled: false,
			wantText: locales.SettingsDefaultAppPartial(4, 12),
		},
		{
			name:     "windows_none",
			status:   fileassoc.Status{State: fileassoc.StateNone, Default: 0, Total: 12, Confirm: fileassoc.ConfirmSystemSettings},
			disabled: false,
			wantText: locales.SettingsDefaultAppNone(),
		},
		{
			name:     "macos_partial_none_selected",
			status:   fileassoc.Status{State: fileassoc.StatePartial, Default: 2, Total: 5, Groups: sampleDefaultAppGroups(), Confirm: fileassoc.ConfirmEachType},
			disabled: true,
			wantText: locales.SettingsDefaultAppPartial(2, 5),
		},
		{
			name:     "linux_partial_auto_selected",
			status:   fileassoc.Status{State: fileassoc.StatePartial, Default: 2, Total: 5, Groups: sampleDefaultAppGroups(), Confirm: fileassoc.ConfirmNone},
			disabled: false,
			wantText: locales.SettingsDefaultAppPartial(2, 5),
		},
		{
			name: "linux_all_disabled",
			status: fileassoc.Status{
				State:   fileassoc.StateAll,
				Default: 1,
				Total:   1,
				Groups:  []fileassoc.GroupStatus{{Name: "Go Source File", Ext: []string{"go"}, State: fileassoc.StateAll, Default: 1, Total: 1}},
				Confirm: fileassoc.ConfirmNone,
			},
			disabled: true,
			wantText: locales.SettingsDefaultAppAll(1),
		},
		{
			name:     "unavailable",
			status:   fileassoc.Status{State: fileassoc.StateUnavailable, Default: 0, Total: 0},
			disabled: true,
			wantText: locales.SettingsDefaultAppUnavailable(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fa := &fakeFileAssoc{
				statusFn: func(context.Context, int) (fileassoc.Status, error) {
					return tc.status, nil
				},
			}
			w := New(Options{FileAssoc: fa})
			t.Cleanup(w.shutdown)
			updates := make(chan func(), 4)
			w.updateFn = func(fn func()) { updates <- fn }

			// Before initial load completes, button must be disabled.
			if !w.defaultApp.buttonDisabled() {
				t.Fatal("button enabled before status loaded")
			}

			w.ensureDefaultAppLoaded()
			if !w.defaultApp.loading || !w.defaultApp.buttonDisabled() {
				t.Fatal("button must be disabled while loading")
			}
			if got := w.defaultApp.statusText(); got != locales.SettingsDefaultAppChecking() {
				t.Fatalf("loading statusText = %q, want %q", got, locales.SettingsDefaultAppChecking())
			}

			waitDefaultAppUpdate(t, updates)
			if got := w.defaultApp.buttonDisabled(); got != tc.disabled {
				t.Fatalf("buttonDisabled() = %v, want %v", got, tc.disabled)
			}
			if got := w.defaultApp.statusText(); got != tc.wantText {
				t.Fatalf("statusText() = %q, want %q", got, tc.wantText)
			}

			// Calling ensureDefaultAppLoaded again uses cached state.
			w.ensureDefaultAppLoaded()
			assertNoDefaultAppUpdate(t, updates)
			if sc, _ := fa.counts(); sc != 1 {
				t.Fatalf("Status calls = %d, want 1", sc)
			}
		})
	}

	// While MakeDefault is running, button switches to Stop (enabled) and duplicate makeDefaultApp is ignored.
	started := make(chan struct{})
	release := make(chan struct{})
	fa := &fakeFileAssoc{
		statusFn: func(context.Context, int) (fileassoc.Status, error) {
			return fileassoc.Status{
				State:   fileassoc.StatePartial,
				Default: 2,
				Total:   5,
				Groups:  sampleDefaultAppGroups(),
				Confirm: fileassoc.ConfirmNone,
			}, nil
		},
		makeFn: func(context.Context, int, []string, fileassoc.Progress) (fileassoc.Outcome, error) {
			close(started)
			<-release
			return fileassoc.OutcomeApplied, nil
		},
	}
	w := New(Options{FileAssoc: fa})
	t.Cleanup(w.shutdown)
	updates := make(chan func(), 4)
	w.updateFn = func(fn func()) { updates <- fn }

	w.ensureDefaultAppLoaded()
	waitDefaultAppUpdate(t, updates)

	w.makeDefaultApp()
	<-started
	if !w.defaultApp.applying {
		t.Fatal("expected applying to be true")
	}
	if got := w.defaultApp.buttonLabel(); got != locales.SettingsDefaultAppStop() {
		t.Fatalf("buttonLabel() while applying = %q, want %q", got, locales.SettingsDefaultAppStop())
	}
	if w.defaultApp.buttonDisabled() {
		t.Fatal("stop button must stay enabled while applying")
	}
	// Duplicate call while applying must be ignored.
	w.makeDefaultApp()
	if _, mc := fa.counts(); mc != 1 {
		t.Fatalf("MakeDefault calls while applying = %d, want 1", mc)
	}
	close(release)
	waitDefaultAppUpdate(t, updates) // MakeDefault completes -> triggers refreshDefaultApp
	waitDefaultAppUpdate(t, updates) // refreshDefaultApp completes
}

func TestDefaultAppSelectionDefaultsAndRefresh(t *testing.T) {
	t.Run("macos_defaults_to_none", func(t *testing.T) {
		fa := &fakeFileAssoc{
			statusFn: func(context.Context, int) (fileassoc.Status, error) {
				return fileassoc.Status{
					State:   fileassoc.StatePartial,
					Default: 2,
					Total:   5,
					Groups:  sampleDefaultAppGroups(),
					Confirm: fileassoc.ConfirmEachType,
				}, nil
			},
		}
		w := New(Options{FileAssoc: fa})
		t.Cleanup(w.shutdown)
		updates := make(chan func(), 4)
		w.updateFn = func(fn func()) { updates <- fn }

		w.ensureDefaultAppLoaded()
		waitDefaultAppUpdate(t, updates)

		if got := w.defaultApp.selectedNames(); len(got) != 0 {
			t.Fatalf("macOS default selectedNames = %v, want empty", got)
		}
		if !w.defaultApp.buttonDisabled() {
			t.Fatal("macOS button should be disabled when nothing is checked")
		}

		// StateAll group cannot be checked.
		w.defaultApp.setGroupSelected("Go Source File", true)
		if w.defaultApp.isGroupSelected("Go Source File") {
			t.Fatal("StateAll group must not become selected")
		}
		w.defaultApp.setGroupSelected("Python Script", true)
		if w.defaultApp.buttonDisabled() {
			t.Fatal("macOS button should be enabled after checking a group")
		}
	})

	t.Run("linux_defaults_to_non_all_and_refresh_preserves_and_drops_all", func(t *testing.T) {
		fa := &fakeFileAssoc{
			statusFn: func(_ context.Context, call int) (fileassoc.Status, error) {
				if call == 1 {
					return fileassoc.Status{
						State:   fileassoc.StatePartial,
						Default: 2,
						Total:   5,
						Groups:  sampleDefaultAppGroups(),
						Confirm: fileassoc.ConfirmNone,
					}, nil
				}
				return fileassoc.Status{
					State:   fileassoc.StatePartial,
					Default: 4,
					Total:   5,
					Groups: []fileassoc.GroupStatus{
						{Name: "Go Source File", Ext: []string{"go"}, State: fileassoc.StateAll, Default: 1, Total: 1},
						{Name: "Python Script", Ext: []string{"py", "pyi", "pyw"}, State: fileassoc.StateAll, Default: 3, Total: 3},
						{Name: "Rust Source File", Ext: []string{"rs"}, State: fileassoc.StateNone, Default: 0, Total: 1, Pending: 1},
						{Name: "Zig Source File", Ext: []string{"zig"}, State: fileassoc.StateNone, Default: 0, Total: 1, Pending: 1},
					},
					Confirm: fileassoc.ConfirmNone,
				}, nil
			},
		}
		w := New(Options{FileAssoc: fa})
		t.Cleanup(w.shutdown)
		updates := make(chan func(), 4)
		w.updateFn = func(fn func()) { updates <- fn }

		w.ensureDefaultAppLoaded()
		waitDefaultAppUpdate(t, updates)

		wantInitial := []string{"Python Script", "Rust Source File"}
		if got := w.defaultApp.selectedNames(); !slices.Equal(got, wantInitial) {
			t.Fatalf("Linux default selectedNames = %v, want %v", got, wantInitial)
		}

		// User unchecks Rust Source File, leaving only Python Script checked.
		w.defaultApp.setGroupSelected("Rust Source File", false)
		if got := w.defaultApp.selectedNames(); !slices.Equal(got, []string{"Python Script"}) {
			t.Fatalf("selectedNames after uncheck = %v, want [Python Script]", got)
		}

		// After refresh: Python Script became StateAll -> automatically unchecked;
		// Rust Source File stayed unchecked; newly appearing Zig Source File stays unchecked.
		w.refreshDefaultApp()
		waitDefaultAppUpdate(t, updates)
		if w.defaultApp.isGroupSelected("Python Script") {
			t.Fatal("Python Script became StateAll and should be automatically unchecked")
		}
		if w.defaultApp.isGroupSelected("Rust Source File") {
			t.Fatal("Rust Source File should remain unchecked across refresh")
		}
		if w.defaultApp.isGroupSelected("Zig Source File") {
			t.Fatal("Zig Source File should remain unchecked on subsequent refresh")
		}
		if got := w.defaultApp.selectedNames(); len(got) != 0 {
			t.Fatalf("selectedNames after refresh = %v, want empty", got)
		}

		// Check Rust Source File, refresh again -> preserved by name!
		w.defaultApp.setGroupSelected("Rust Source File", true)
		w.refreshDefaultApp()
		waitDefaultAppUpdate(t, updates)
		if got := w.defaultApp.selectedNames(); !slices.Equal(got, []string{"Rust Source File"}) {
			t.Fatalf("selectedNames after 2nd refresh = %v, want [Rust Source File]", got)
		}
	})
}

func TestDefaultAppSelectAllStates(t *testing.T) {
	fa := &fakeFileAssoc{
		statusFn: func(context.Context, int) (fileassoc.Status, error) {
			return fileassoc.Status{
				State:   fileassoc.StatePartial,
				Default: 2,
				Total:   5,
				Groups:  sampleDefaultAppGroups(),
				Confirm: fileassoc.ConfirmEachType,
			}, nil
		},
	}
	w := New(Options{FileAssoc: fa})
	t.Cleanup(w.shutdown)
	updates := make(chan func(), 4)
	w.updateFn = func(fn func()) { updates <- fn }

	w.ensureDefaultAppLoaded()
	waitDefaultAppUpdate(t, updates)

	if got := w.defaultApp.selectAllState(); got != ui.CheckOff {
		t.Fatalf("selectAllState (0 selected) = %v, want CheckOff", got)
	}

	w.defaultApp.setGroupSelected("Python Script", true)
	if got := w.defaultApp.selectAllState(); got != ui.CheckMixed {
		t.Fatalf("selectAllState (1 of 2 selectable) = %v, want CheckMixed", got)
	}

	w.defaultApp.setAllSelected(true)
	if got := w.defaultApp.selectAllState(); got != ui.CheckOn {
		t.Fatalf("selectAllState (all selectable checked) = %v, want CheckOn", got)
	}
	if w.defaultApp.isGroupSelected("Go Source File") {
		t.Fatal("Select All must not check StateAll groups")
	}
	if got := w.defaultApp.selectedNames(); !slices.Equal(got, []string{"Python Script", "Rust Source File"}) {
		t.Fatalf("selectedNames after Select All = %v", got)
	}

	w.defaultApp.setAllSelected(false)
	if got := w.defaultApp.selectAllState(); got != ui.CheckOff {
		t.Fatalf("selectAllState after deselect all = %v, want CheckOff", got)
	}
}

func TestDefaultAppMakeDefaultReceivesSelectedNamesAndPendingSum(t *testing.T) {
	groups := []fileassoc.GroupStatus{
		{Name: "Go Source File", Ext: []string{"go"}, State: fileassoc.StateAll, Default: 1, Total: 1, Pending: 0},
		{Name: "Python Script", Ext: []string{"py", "pyi", "pyw"}, State: fileassoc.StatePartial, Default: 1, Total: 3, Pending: 2},
		{Name: "Rust Source File", Ext: []string{"rs"}, State: fileassoc.StateNone, Default: 0, Total: 1, Pending: 1},
		{Name: "Shell Script", Ext: []string{"sh", "bash"}, State: fileassoc.StateNone, Default: 0, Total: 2, Pending: 3},
	}
	fa := &fakeFileAssoc{
		statusFn: func(context.Context, int) (fileassoc.Status, error) {
			return fileassoc.Status{
				State:   fileassoc.StatePartial,
				Default: 2,
				Total:   7,
				Groups:  groups,
				Confirm: fileassoc.ConfirmEachType,
			}, nil
		},
	}
	w := New(Options{FileAssoc: fa})
	t.Cleanup(w.shutdown)
	updates := make(chan func(), 4)
	w.updateFn = func(fn func()) { updates <- fn }

	w.ensureDefaultAppLoaded()
	waitDefaultAppUpdate(t, updates)

	if hints := w.defaultApp.macOSHintTexts(); len(hints) != 0 {
		t.Fatalf("expected no macOS hints when button is disabled, got %v", hints)
	}

	w.defaultApp.setGroupSelected("Python Script", true)
	w.defaultApp.setGroupSelected("Shell Script", true)
	if got := w.defaultApp.selectedPendingCount(); got != 5 {
		t.Fatalf("selectedPendingCount() = %d, want 5", got)
	}
	wantHints := []string{
		locales.SettingsDefaultAppConfirmHint(5),
		locales.SettingsDefaultAppFinderHint(),
	}
	if hints := w.defaultApp.macOSHintTexts(); !slices.Equal(hints, wantHints) {
		t.Fatalf("macOSHintTexts() = %v, want %v", hints, wantHints)
	}

	w.makeDefaultApp()
	waitDefaultAppUpdate(t, updates) // MakeDefault completes -> refreshDefaultApp
	waitDefaultAppUpdate(t, updates) // refreshDefaultApp completes

	wantNames := []string{"Python Script", "Shell Script"}
	if got := fa.receivedNames(); !slices.Equal(got, wantNames) {
		t.Fatalf("MakeDefault received names = %v, want %v", got, wantNames)
	}
}

func TestDefaultAppProgressChecksGeneration(t *testing.T) {
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var firstProgress fileassoc.Progress

	fa := &fakeFileAssoc{
		statusFn: func(context.Context, int) (fileassoc.Status, error) {
			return fileassoc.Status{
				State:   fileassoc.StatePartial,
				Default: 2,
				Total:   5,
				Groups:  sampleDefaultAppGroups(),
				Confirm: fileassoc.ConfirmEachType,
			}, nil
		},
		makeFn: func(_ context.Context, call int, _ []string, progress fileassoc.Progress) (fileassoc.Outcome, error) {
			if call == 1 {
				firstProgress = progress
				progress(1, 3)
				close(firstStarted)
				<-releaseFirst
				return fileassoc.OutcomeApplied, nil
			}
			progress(2, 4)
			return fileassoc.OutcomeApplied, nil
		},
	}

	w := New(Options{FileAssoc: fa})
	t.Cleanup(w.shutdown)
	updates := make(chan func(), 8)
	w.updateFn = func(fn func()) { updates <- fn }

	w.ensureDefaultAppLoaded()
	waitDefaultAppUpdate(t, updates)

	w.defaultApp.setGroupSelected("Python Script", true)
	w.defaultApp.setGroupSelected("Rust Source File", true)

	// Gen 1 MakeDefault reports (1, 3)
	w.makeDefaultApp()
	<-firstStarted
	waitDefaultAppUpdate(t, updates)
	if got := w.defaultApp.progressText(); got != locales.SettingsDefaultAppProgressConfirm(1, 3) {
		t.Fatalf("progressText() = %q, want %q", got, locales.SettingsDefaultAppProgressConfirm(1, 3))
	}

	// Supersede gen 1 with refreshDefaultApp (gen increments, applying=false), then start gen 2 MakeDefault.
	w.refreshDefaultApp()
	waitDefaultAppUpdate(t, updates)
	// A late progress callback from gen 1 must be discarded.
	firstProgress(99, 99)
	waitDefaultAppUpdate(t, updates)
	if w.defaultApp.progressDone != 0 || w.defaultApp.progressTotal != 0 {
		t.Fatalf("stale progress mutated state: done=%d total=%d", w.defaultApp.progressDone, w.defaultApp.progressTotal)
	}

	// Complete gen 1 cleanly (stale completion ignored).
	close(releaseFirst)
	waitDefaultAppUpdate(t, updates)
	if w.defaultApp.applying {
		t.Fatal("stale MakeDefault completion set applying")
	}

	// Start gen 2 MakeDefault and verify Linux progress format too.
	w.defaultApp.status.Confirm = fileassoc.ConfirmNone
	w.makeDefaultApp()
	waitDefaultAppUpdate(t, updates) // progress(2, 4)
	if got := w.defaultApp.progressText(); got != locales.SettingsDefaultAppProgress(2, 4) {
		t.Fatalf("Linux progressText() = %q, want %q", got, locales.SettingsDefaultAppProgress(2, 4))
	}
	waitDefaultAppUpdate(t, updates) // MakeDefault completes
	waitDefaultAppUpdate(t, updates) // refresh completes

	// Calling gen 1 progress after completion is also ignored.
	firstProgress(88, 88)
	waitDefaultAppUpdate(t, updates)
	if w.defaultApp.progressDone != 0 || w.defaultApp.progressTotal != 0 {
		t.Fatalf("post-completion stale progress mutated state: done=%d total=%d", w.defaultApp.progressDone, w.defaultApp.progressTotal)
	}
}

func TestDefaultAppStopCancelsApplyCtx(t *testing.T) {
	started := make(chan struct{})
	var seenCtx context.Context
	var statusCall int

	fa := &fakeFileAssoc{
		statusFn: func(context.Context, int) (fileassoc.Status, error) {
			statusCall++
			if statusCall == 1 {
				return fileassoc.Status{
					State:   fileassoc.StatePartial,
					Default: 2,
					Total:   5,
					Groups:  sampleDefaultAppGroups(),
					Confirm: fileassoc.ConfirmEachType,
				}, nil
			}
			// Python Script finished before stop; Rust Source File stays StateNone.
			return fileassoc.Status{
				State:   fileassoc.StatePartial,
				Default: 4,
				Total:   5,
				Groups: []fileassoc.GroupStatus{
					{Name: "Go Source File", Ext: []string{"go"}, State: fileassoc.StateAll, Default: 1, Total: 1},
					{Name: "Python Script", Ext: []string{"py", "pyi", "pyw"}, State: fileassoc.StateAll, Default: 3, Total: 3},
					{Name: "Rust Source File", Ext: []string{"rs"}, State: fileassoc.StateNone, Default: 0, Total: 1, Pending: 1},
				},
				Confirm: fileassoc.ConfirmEachType,
			}, nil
		},
		makeFn: func(ctx context.Context, _ int, _ []string, _ fileassoc.Progress) (fileassoc.Outcome, error) {
			seenCtx = ctx
			close(started)
			<-ctx.Done()
			return 0, fmt.Errorf("aborted: %w", ctx.Err())
		},
	}

	w := New(Options{FileAssoc: fa})
	t.Cleanup(w.shutdown)
	updates := make(chan func(), 8)
	w.updateFn = func(fn func()) { updates <- fn }

	w.ensureDefaultAppLoaded()
	waitDefaultAppUpdate(t, updates)

	w.defaultApp.setGroupSelected("Python Script", true)
	w.defaultApp.setGroupSelected("Rust Source File", true)
	w.makeDefaultApp()
	<-started

	if seenCtx == nil || seenCtx == w.ctx {
		t.Fatalf("MakeDefault ctx=%v, want child ctx derived from w.ctx=%v", seenCtx, w.ctx)
	}
	if seenCtx.Err() != nil {
		t.Fatalf("expected apply ctx active before stop, got %v", seenCtx.Err())
	}

	w.stopDefaultApp()
	if !errors.Is(seenCtx.Err(), context.Canceled) {
		t.Fatalf("expected apply ctx canceled after stop, got %v", seenCtx.Err())
	}
	if w.ctx.Err() != nil {
		t.Fatalf("w.ctx must remain active after stopDefaultApp, got %v", w.ctx.Err())
	}

	waitDefaultAppUpdate(t, updates) // MakeDefault returns context.Canceled -> refresh
	waitDefaultAppUpdate(t, updates) // Status completes

	if w.defaultApp.applying {
		t.Fatal("applying should be false after stop")
	}
	if w.defaultApp.err != nil {
		t.Fatalf("stop should not set error, got %v", w.defaultApp.err)
	}
	if got := w.defaultApp.noticeText(); got != locales.SettingsDefaultAppStopped() {
		t.Fatalf("noticeText() = %q, want %q", got, locales.SettingsDefaultAppStopped())
	}
	if w.defaultApp.isGroupSelected("Python Script") {
		t.Fatal("completed Python Script should be auto-unchecked")
	}
	if !w.defaultApp.isGroupSelected("Rust Source File") {
		t.Fatal("incomplete Rust Source File should remain checked")
	}

	// Window shutdown while MakeDefault is running also cancels the derived apply ctx.
	shutdownStarted := make(chan struct{})
	shutdownRelease := make(chan struct{})
	var shutdownCtx context.Context
	fa2 := &fakeFileAssoc{
		statusFn: func(context.Context, int) (fileassoc.Status, error) {
			return fileassoc.Status{
				State:   fileassoc.StatePartial,
				Default: 2,
				Total:   5,
				Groups:  sampleDefaultAppGroups(),
				Confirm: fileassoc.ConfirmNone,
			}, nil
		},
		makeFn: func(ctx context.Context, _ int, _ []string, _ fileassoc.Progress) (fileassoc.Outcome, error) {
			shutdownCtx = ctx
			close(shutdownStarted)
			<-shutdownRelease
			return 0, ctx.Err()
		},
	}
	w2 := New(Options{FileAssoc: fa2})
	updates2 := make(chan func(), 4)
	w2.updateFn = func(fn func()) { updates2 <- fn }
	w2.ensureDefaultAppLoaded()
	waitDefaultAppUpdate(t, updates2)
	w2.makeDefaultApp()
	<-shutdownStarted
	if shutdownCtx.Err() != nil {
		t.Fatalf("expected active apply ctx before shutdown, got %v", shutdownCtx.Err())
	}
	w2.shutdown()
	if !errors.Is(shutdownCtx.Err(), context.Canceled) {
		t.Fatalf("expected apply ctx canceled on shutdown, got %v", shutdownCtx.Err())
	}
	close(shutdownRelease)
}

func TestDefaultAppErrDeclinedShowsNoticeAndRefreshes(t *testing.T) {
	fa := &fakeFileAssoc{
		statusFn: func(_ context.Context, call int) (fileassoc.Status, error) {
			if call == 1 {
				return fileassoc.Status{
					State:   fileassoc.StatePartial,
					Default: 2,
					Total:   5,
					Groups:  sampleDefaultAppGroups(),
					Confirm: fileassoc.ConfirmEachType,
				}, nil
			}
			return fileassoc.Status{
				State:   fileassoc.StatePartial,
				Default: 4,
				Total:   5,
				Groups: []fileassoc.GroupStatus{
					{Name: "Go Source File", Ext: []string{"go"}, State: fileassoc.StateAll, Default: 1, Total: 1},
					{Name: "Python Script", Ext: []string{"py", "pyi", "pyw"}, State: fileassoc.StateAll, Default: 3, Total: 3},
					{Name: "Rust Source File", Ext: []string{"rs"}, State: fileassoc.StateNone, Default: 0, Total: 1, Pending: 1},
				},
				Confirm: fileassoc.ConfirmEachType,
			}, nil
		},
		makeFn: func(context.Context, int, []string, fileassoc.Progress) (fileassoc.Outcome, error) {
			return 0, fmt.Errorf("user declined: %w", fileassoc.ErrDeclined)
		},
	}

	w := New(Options{FileAssoc: fa})
	t.Cleanup(w.shutdown)
	updates := make(chan func(), 8)
	w.updateFn = func(fn func()) { updates <- fn }

	w.ensureDefaultAppLoaded()
	waitDefaultAppUpdate(t, updates)

	w.defaultApp.setGroupSelected("Python Script", true)
	w.defaultApp.setGroupSelected("Rust Source File", true)
	w.makeDefaultApp()

	waitDefaultAppUpdate(t, updates) // MakeDefault returns ErrDeclined -> triggers refresh
	waitDefaultAppUpdate(t, updates) // Status refresh completes

	if sc, mc := fa.counts(); sc != 2 || mc != 1 {
		t.Fatalf("counts = (status=%d, make=%d), want (2, 1)", sc, mc)
	}
	if w.defaultApp.err != nil {
		t.Fatalf("ErrDeclined must not be treated as error, got err=%v", w.defaultApp.err)
	}
	if got := w.defaultApp.noticeText(); got != locales.SettingsDefaultAppDeclined() {
		t.Fatalf("noticeText() = %q, want %q", got, locales.SettingsDefaultAppDeclined())
	}
	if got := w.defaultApp.statusText(); got != locales.SettingsDefaultAppPartial(4, 5) {
		t.Fatalf("statusText() after refresh = %q, want %q", got, locales.SettingsDefaultAppPartial(4, 5))
	}
	if w.defaultApp.isGroupSelected("Python Script") {
		t.Fatal("Python Script became StateAll and should be unchecked")
	}
	if !w.defaultApp.isGroupSelected("Rust Source File") {
		t.Fatal("Rust Source File should remain checked")
	}
}

func TestDefaultAppStaleGenerationDiscarded(t *testing.T) {
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	secondReady := make(chan struct{})
	makeStarted := make(chan struct{})
	releaseMake := make(chan struct{})

	fa := &fakeFileAssoc{
		statusFn: func(_ context.Context, call int) (fileassoc.Status, error) {
			switch call {
			case 1:
				close(firstStarted)
				<-releaseFirst
				return fileassoc.Status{State: fileassoc.StateNone, Default: 0, Total: 5, Confirm: fileassoc.ConfirmSystemSettings}, nil
			case 2:
				close(secondReady)
				return fileassoc.Status{State: fileassoc.StateAll, Default: 10, Total: 10, Confirm: fileassoc.ConfirmSystemSettings}, nil
			default:
				return fileassoc.Status{State: fileassoc.StatePartial, Default: 3, Total: 10, Confirm: fileassoc.ConfirmSystemSettings}, nil
			}
		},
		makeFn: func(context.Context, int, []string, fileassoc.Progress) (fileassoc.Outcome, error) {
			close(makeStarted)
			<-releaseMake
			return fileassoc.OutcomeSystemSettings, nil
		},
	}
	w := New(Options{FileAssoc: fa})
	t.Cleanup(w.shutdown)
	updates := make(chan func(), 8)
	w.updateFn = func(fn func()) { updates <- fn }

	// Start gen 1 Status, then supersede with gen 2 Status.
	w.refreshDefaultApp()
	<-firstStarted
	w.refreshDefaultApp()
	<-secondReady

	// Run gen 2 completion first.
	waitDefaultAppUpdate(t, updates)
	if w.defaultApp.status.State != fileassoc.StateAll || w.defaultApp.status.Total != 10 {
		t.Fatalf("after gen 2, status = %+v, want StateAll(10)", w.defaultApp.status)
	}

	// Release stale gen 1 Status; its update must be discarded.
	close(releaseFirst)
	waitDefaultAppUpdate(t, updates)
	if w.defaultApp.status.State != fileassoc.StateAll || w.defaultApp.status.Total != 10 {
		t.Fatalf("stale gen 1 overwrote status: %+v", w.defaultApp.status)
	}

	// Start MakeDefault (from a fresh partial state), then supersede it with refreshDefaultApp.
	w.refreshDefaultApp()
	waitDefaultAppUpdate(t, updates) // call 3 -> StatePartial(3, 10)
	if w.defaultApp.buttonDisabled() {
		t.Fatal("expected enabled button for StatePartial")
	}

	w.makeDefaultApp()
	<-makeStarted
	w.refreshDefaultApp()
	waitDefaultAppUpdate(t, updates) // call 4 -> StatePartial(3, 10)

	// Release stale MakeDefault; its OutcomeSystemSettings must be discarded.
	close(releaseMake)
	waitDefaultAppUpdate(t, updates)
	if w.defaultApp.systemSettingsHint || w.defaultApp.refreshOnFocus {
		t.Fatalf("stale MakeDefault mutated state: hint=%v refreshOnFocus=%v",
			w.defaultApp.systemSettingsHint, w.defaultApp.refreshOnFocus)
	}
	if w.defaultApp.applying {
		t.Fatal("applying remained true after refresh superseded MakeDefault")
	}
}

func TestDefaultAppErrors(t *testing.T) {
	statusErr := errors.New("status boom")
	makeErr := errors.New("make boom")

	var failStatus, failMake bool
	fa := &fakeFileAssoc{
		statusFn: func(context.Context, int) (fileassoc.Status, error) {
			if failStatus {
				return fileassoc.Status{}, statusErr
			}
			return fileassoc.Status{
				State:   fileassoc.StateNone,
				Total:   6,
				Groups:  []fileassoc.GroupStatus{{Name: "Python Script", Ext: []string{"py"}, State: fileassoc.StateNone, Total: 1, Pending: 1}},
				Confirm: fileassoc.ConfirmNone,
			}, nil
		},
		makeFn: func(context.Context, int, []string, fileassoc.Progress) (fileassoc.Outcome, error) {
			if failMake {
				return 0, makeErr
			}
			return fileassoc.OutcomeApplied, nil
		},
	}

	w := New(Options{FileAssoc: fa})
	t.Cleanup(w.shutdown)
	updates := make(chan func(), 4)
	w.updateFn = func(fn func()) { updates <- fn }

	// 1. Initial Status error: error message shown, button enabled to allow retry, no per-frame retry loop.
	failStatus = true
	w.ensureDefaultAppLoaded()
	waitDefaultAppUpdate(t, updates)
	if !w.defaultApp.loaded || w.defaultApp.loading {
		t.Fatalf("unexpected flags after status error: loaded=%v loading=%v", w.defaultApp.loaded, w.defaultApp.loading)
	}
	if got := w.defaultApp.statusText(); got != locales.SettingsDefaultAppCheckFailed(statusErr.Error()) {
		t.Fatalf("status error text = %q, want %q", got, locales.SettingsDefaultAppCheckFailed(statusErr.Error()))
	}
	if w.defaultApp.buttonDisabled() {
		t.Fatal("button should stay enabled after status error")
	}
	w.ensureDefaultAppLoaded()
	assertNoDefaultAppUpdate(t, updates)
	if sc, _ := fa.counts(); sc != 1 {
		t.Fatalf("Status calls after cached error = %d, want 1", sc)
	}

	// 2. MakeDefault error: error message shown, re-reads status, button stays enabled for retry.
	failStatus = false
	w.refreshDefaultApp()
	waitDefaultAppUpdate(t, updates)

	failMake = true
	w.makeDefaultApp()
	waitDefaultAppUpdate(t, updates) // MakeDefault completes -> starts post-apply Status refresh
	waitDefaultAppUpdate(t, updates) // post-apply Status refresh completes
	if w.defaultApp.applying || w.defaultApp.loading {
		t.Fatalf("unexpected flags after MakeDefault error: applying=%v loading=%v", w.defaultApp.applying, w.defaultApp.loading)
	}
	if got := w.defaultApp.statusText(); got != locales.SettingsDefaultAppSetFailed(makeErr.Error()) {
		t.Fatalf("make error text = %q, want %q", got, locales.SettingsDefaultAppSetFailed(makeErr.Error()))
	}
	if w.defaultApp.buttonDisabled() {
		t.Fatal("button should stay enabled after MakeDefault error")
	}

	// 3. Retry MakeDefault succeeds with OutcomeApplied and refreshes status.
	failMake = false
	fa.statusFn = func(context.Context, int) (fileassoc.Status, error) {
		return fileassoc.Status{
			State:   fileassoc.StateAll,
			Default: 6,
			Total:   6,
			Groups:  []fileassoc.GroupStatus{{Name: "Python Script", Ext: []string{"py"}, State: fileassoc.StateAll, Default: 1, Total: 1}},
			Confirm: fileassoc.ConfirmNone,
		}, nil
	}
	w.makeDefaultApp()
	waitDefaultAppUpdate(t, updates) // MakeDefault completes -> starts refreshDefaultApp
	waitDefaultAppUpdate(t, updates) // refreshDefaultApp completes
	if w.defaultApp.err != nil {
		t.Fatalf("unexpected error after retry: %v", w.defaultApp.err)
	}
	if w.defaultApp.status.State != fileassoc.StateAll || !w.defaultApp.buttonDisabled() {
		t.Fatalf("expected StateAll and disabled button, got status=%+v disabled=%v",
			w.defaultApp.status, w.defaultApp.buttonDisabled())
	}
}

func TestDefaultAppOutcomeSystemSettingsRefreshesOnFocus(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var makeCtx context.Context

	fa := &fakeFileAssoc{
		statusFn: func(_ context.Context, call int) (fileassoc.Status, error) {
			if call == 1 {
				return fileassoc.Status{State: fileassoc.StateNone, Default: 0, Total: 15, Confirm: fileassoc.ConfirmSystemSettings}, nil
			}
			return fileassoc.Status{State: fileassoc.StateAll, Default: 15, Total: 15, Confirm: fileassoc.ConfirmSystemSettings}, nil
		},
		makeFn: func(ctx context.Context, _ int, _ []string, _ fileassoc.Progress) (fileassoc.Outcome, error) {
			makeCtx = ctx
			close(started)
			<-release
			return fileassoc.OutcomeSystemSettings, nil
		},
	}

	w := New(Options{FileAssoc: fa})
	t.Cleanup(w.shutdown)
	updates := make(chan func(), 4)
	w.updateFn = func(fn func()) { updates <- fn }

	// Focus before any OutcomeSystemSettings is a no-op.
	w.defaultAppFocused()
	assertNoDefaultAppUpdate(t, updates)

	w.ensureDefaultAppLoaded()
	waitDefaultAppUpdate(t, updates)

	w.makeDefaultApp()
	<-started
	close(release)
	waitDefaultAppUpdate(t, updates)

	if fa.receivedNames() != nil {
		t.Fatalf("ConfirmSystemSettings should pass nil names, got %v", fa.receivedNames())
	}
	if !w.defaultApp.systemSettingsHint || !w.defaultApp.refreshOnFocus {
		t.Fatalf("expected systemSettingsHint and refreshOnFocus after OutcomeSystemSettings, got hint=%v refresh=%v",
			w.defaultApp.systemSettingsHint, w.defaultApp.refreshOnFocus)
	}
	if w.defaultApp.buttonDisabled() {
		t.Fatal("button should remain enabled after OutcomeSystemSettings")
	}
	texts := w.defaultAppSearchTexts(catFiles)
	for _, want := range []string{
		locales.SettingsDefaultAppTitle(),
		locales.SettingsDefaultAppNone(),
		locales.SettingsDefaultAppButton(),
		locales.SettingsDefaultAppSystemSettings(),
	} {
		if !slices.Contains(texts, want) {
			t.Errorf("defaultAppSearchTexts missing %q in %v", want, texts)
		}
	}
	if sc, _ := fa.counts(); sc != 1 {
		t.Fatalf("Status calls before focus = %d, want 1", sc)
	}

	// Regaining window focus re-reads Status and clears the System Settings hint.
	w.defaultAppFocused()
	waitDefaultAppUpdate(t, updates)

	if w.defaultApp.systemSettingsHint || w.defaultApp.refreshOnFocus {
		t.Fatalf("expected hint and refreshOnFocus cleared after focus refresh, got hint=%v refresh=%v",
			w.defaultApp.systemSettingsHint, w.defaultApp.refreshOnFocus)
	}
	if w.defaultApp.status.State != fileassoc.StateAll || !w.defaultApp.buttonDisabled() {
		t.Fatalf("expected StateAll and disabled button after focus refresh, got status=%+v disabled=%v",
			w.defaultApp.status, w.defaultApp.buttonDisabled())
	}

	// Subsequent focus does not re-read Status.
	w.defaultAppFocused()
	assertNoDefaultAppUpdate(t, updates)
	if sc, mc := fa.counts(); sc != 2 || mc != 1 {
		t.Fatalf("counts = (status=%d, make=%d), want (2, 1)", sc, mc)
	}

	// Verify Status received w.ctx and shutdown cancels w.ctx (and any child apply ctx).
	fa.mu.Lock()
	ctx := fa.lastCtx
	fa.mu.Unlock()
	if ctx == nil || ctx != w.ctx {
		t.Fatalf("FileAssoc Status received ctx=%v, want w.ctx=%v", ctx, w.ctx)
	}
	if makeCtx == nil {
		t.Fatal("expected MakeDefault ctx")
	}
	w.shutdown()
	if ctx.Err() == nil || makeCtx.Err() == nil {
		t.Fatalf("expected w.ctx and child ctx canceled on shutdown, got ctx=%v makeCtx=%v", ctx.Err(), makeCtx.Err())
	}
}

func TestDefaultAppSearchTexts(t *testing.T) {
	fa := &fakeFileAssoc{
		statusFn: func(context.Context, int) (fileassoc.Status, error) {
			return fileassoc.Status{
				State:   fileassoc.StatePartial,
				Default: 2,
				Total:   5,
				Groups:  sampleDefaultAppGroups(),
				Confirm: fileassoc.ConfirmEachType,
			}, nil
		},
	}
	w := New(Options{FileAssoc: fa})
	t.Cleanup(w.shutdown)
	updates := make(chan func(), 4)
	w.updateFn = func(fn func()) { updates <- fn }

	w.ensureDefaultAppLoaded()
	waitDefaultAppUpdate(t, updates)

	w.defaultApp.setGroupSelected("Python Script", true)
	texts := w.defaultAppSearchTexts(catFiles)
	for _, want := range []string{
		locales.SettingsDefaultAppTitle(),
		locales.SettingsDefaultAppPartial(2, 5),
		locales.SettingsDefaultAppButton(),
		locales.SettingsDefaultAppSelectAll(),
		"Go Source File",
		".go",
		"Python Script",
		".py .pyi .pyw",
		"Rust Source File",
		".rs",
		locales.SettingsDefaultAppGroupAll(),
		locales.SettingsDefaultAppGroupPartial(1, 3),
		locales.SettingsDefaultAppConfirmHint(2),
		locales.SettingsDefaultAppFinderHint(),
	} {
		if !slices.Contains(texts, want) {
			t.Errorf("defaultAppSearchTexts missing %q in %v", want, texts)
		}
	}
}

func TestDefaultAppNilServiceIsNoop(t *testing.T) {
	w := New(Options{})
	t.Cleanup(w.shutdown)
	w.ensureDefaultAppLoaded()
	w.refreshDefaultApp()
	w.makeDefaultApp()
	w.stopDefaultApp()
	w.defaultAppFocused()
	if w.defaultApp.loading || w.defaultApp.applying || w.defaultApp.loaded {
		t.Fatalf("nil FileAssoc changed defaultAppState: %+v", w.defaultApp)
	}
}
