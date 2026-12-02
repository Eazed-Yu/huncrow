package app

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/fileassoc"
	"github.com/Licoy/huncrow/locales"
)

type fakeFileAssoc struct {
	mu          sync.Mutex
	statusCalls int
	makeCalls   int
	lastCtx     context.Context
	statusFn    func(ctx context.Context, call int) (fileassoc.Status, error)
	makeFn      func(ctx context.Context, call int) (fileassoc.Outcome, error)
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
	f.lastCtx = ctx
	fn := f.makeFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, call)
	}
	return fileassoc.OutcomeApplied, nil
}

func (f *fakeFileAssoc) counts() (statusCalls, makeCalls int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.statusCalls, f.makeCalls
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

func TestDefaultAppButtonAvailabilityByState(t *testing.T) {
	cases := []struct {
		name     string
		status   fileassoc.Status
		disabled bool
		wantText string
	}{
		{
			name:     "all",
			status:   fileassoc.Status{State: fileassoc.StateAll, Default: 12, Total: 12},
			disabled: true,
			wantText: locales.SettingsDefaultAppAll(12),
		},
		{
			name:     "partial",
			status:   fileassoc.Status{State: fileassoc.StatePartial, Default: 4, Total: 12},
			disabled: false,
			wantText: locales.SettingsDefaultAppPartial(4, 12),
		},
		{
			name:     "none",
			status:   fileassoc.Status{State: fileassoc.StateNone, Default: 0, Total: 12},
			disabled: false,
			wantText: locales.SettingsDefaultAppNone(),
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

	// While MakeDefault is running, button must be disabled and clicks ignored.
	started := make(chan struct{})
	release := make(chan struct{})
	fa := &fakeFileAssoc{
		statusFn: func(context.Context, int) (fileassoc.Status, error) {
			return fileassoc.Status{State: fileassoc.StateNone, Total: 8}, nil
		},
		makeFn: func(context.Context, int) (fileassoc.Outcome, error) {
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
	if !w.defaultApp.applying || !w.defaultApp.buttonDisabled() {
		t.Fatal("button must be disabled while applying")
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
				return fileassoc.Status{State: fileassoc.StateNone, Default: 0, Total: 5}, nil
			case 2:
				close(secondReady)
				return fileassoc.Status{State: fileassoc.StateAll, Default: 10, Total: 10}, nil
			default:
				return fileassoc.Status{State: fileassoc.StatePartial, Default: 3, Total: 10}, nil
			}
		},
		makeFn: func(context.Context, int) (fileassoc.Outcome, error) {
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
			return fileassoc.Status{State: fileassoc.StateNone, Total: 6}, nil
		},
		makeFn: func(context.Context, int) (fileassoc.Outcome, error) {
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

	// 2. MakeDefault error: error message shown, button stays enabled.
	failStatus = false
	w.refreshDefaultApp()
	waitDefaultAppUpdate(t, updates)

	failMake = true
	w.makeDefaultApp()
	waitDefaultAppUpdate(t, updates)
	if w.defaultApp.applying {
		t.Fatal("applying should be false after MakeDefault error")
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
		return fileassoc.Status{State: fileassoc.StateAll, Default: 6, Total: 6}, nil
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
	fa := &fakeFileAssoc{
		statusFn: func(_ context.Context, call int) (fileassoc.Status, error) {
			if call == 1 {
				return fileassoc.Status{State: fileassoc.StateNone, Default: 0, Total: 15}, nil
			}
			return fileassoc.Status{State: fileassoc.StateAll, Default: 15, Total: 15}, nil
		},
		makeFn: func(context.Context, int) (fileassoc.Outcome, error) {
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
	waitDefaultAppUpdate(t, updates)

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

	// Verify w.ctx was passed and canceled on shutdown.
	fa.mu.Lock()
	ctx := fa.lastCtx
	fa.mu.Unlock()
	if ctx == nil || ctx != w.ctx {
		t.Fatalf("FileAssoc received ctx=%v, want w.ctx=%v", ctx, w.ctx)
	}
	w.shutdown()
	if ctx.Err() == nil {
		t.Fatal("expected w.ctx canceled on shutdown")
	}
}

func TestDefaultAppNilServiceIsNoop(t *testing.T) {
	w := New(Options{})
	t.Cleanup(w.shutdown)
	w.ensureDefaultAppLoaded()
	w.refreshDefaultApp()
	w.makeDefaultApp()
	w.defaultAppFocused()
	if w.defaultApp.loading || w.defaultApp.applying || w.defaultApp.loaded {
		t.Fatalf("nil FileAssoc changed defaultAppState: %+v", w.defaultApp)
	}
}
