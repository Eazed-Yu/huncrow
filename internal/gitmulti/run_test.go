package gitmulti

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/Licoy/huncrow/internal/gitx"
)

func TestRunKeepsInputOrderAfterFailure(t *testing.T) {
	targets := newRunTargets(t, 3)
	synctest.Test(t, func(t *testing.T) {
		started := make(chan int, len(targets))
		release := make([]chan error, len(targets))
		for i := range release {
			release[i] = make(chan error, 1)
			defer close(release[i])
		}
		done := make(chan Results, 1)
		go func() {
			done <- Run(t.Context(), targets, 2, func(_ context.Context, target Target) error {
				i := slices.Index(targets, target)
				started <- i
				return <-release[i]
			})
		}()

		synctest.Wait()
		if len(started) != 2 {
			t.Fatalf("%d callbacks started, want 2", len(started))
		}
		// Finish the later target first, while the other target stays blocked.
		failed := max(<-started, <-started)
		release[failed] <- gitx.ErrAuthRequired
		synctest.Wait()
		if len(started) != 1 {
			t.Fatal("the remaining target did not start after the failure")
		}
		want := make(Results, len(targets))
		for i, target := range targets {
			want[i] = Result{Target: target}
			if i == failed {
				want[i].Err = gitx.ErrAuthRequired
			} else {
				release[i] <- nil
			}
		}
		assertRunResults(t, <-done, want)
	})
}

func TestRunConcurrencyLimit(t *testing.T) {
	targets := newRunTargets(t, 4)
	for _, test := range []struct {
		limit int
		want  int32
	}{
		{limit: 2, want: 2},
		{limit: 0, want: 1},
		{limit: -3, want: 1},
	} {
		t.Run(fmt.Sprintf("limit=%d", test.limit), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var active atomic.Int32
				release := make(chan struct{}, len(targets))
				defer close(release)
				done := make(chan Results, 1)
				go func() {
					done <- Run(t.Context(), targets, test.limit, func(context.Context, Target) error {
						if n := active.Add(1); n > test.want {
							t.Errorf("%d callbacks active, limit is %d", n, test.want)
						}
						defer active.Add(-1)
						<-release
						return nil
					})
				}()

				synctest.Wait()
				if n := active.Load(); n != test.want {
					t.Fatalf("%d callbacks active, want %d", n, test.want)
				}
				for range targets {
					release <- struct{}{}
				}
				if got := <-done; len(got) != len(targets) || got.Err() != nil {
					t.Fatalf("Run = %+v, want %d successes", got, len(targets))
				}
			})
		})
	}
}

func TestRunWaitsForStartedTargetsOnCancel(t *testing.T) {
	targets := newRunTargets(t, 3)
	startedErr := errors.New("started operation finished with its own error")
	synctest.Test(t, func(t *testing.T) {
		const limit = 2
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		started := make(chan Target, len(targets))
		canceled := make(chan error, len(targets))
		release := make(chan struct{}, 1)
		defer close(release)
		done := make(chan Results, 1)
		go func() {
			done <- Run(ctx, targets, limit, func(ctx context.Context, target Target) error {
				started <- target
				<-ctx.Done()
				canceled <- ctx.Err()
				<-release
				return startedErr
			})
		}()
		synctest.Wait()
		if len(started) != limit {
			t.Fatalf("%d callbacks started, want %d", len(started), limit)
		}
		first, second := <-started, <-started
		cancel()
		synctest.Wait()
		if len(canceled) != limit {
			t.Fatalf("%d callbacks observed cancellation, want %d", len(canceled), limit)
		}
		for range limit {
			if err := <-canceled; err != context.Canceled {
				t.Fatalf("callback context error = %v, want context.Canceled", err)
			}
			if len(done) != 0 {
				t.Fatal("Run returned before all started callbacks finished")
			}
			release <- struct{}{}
			synctest.Wait()
		}
		if len(started) != 0 {
			t.Fatalf("%d callbacks started after cancellation", len(started))
		}

		want := make(Results, len(targets))
		for i, target := range targets {
			want[i] = Result{Target: target, Err: context.Canceled, Skipped: true}
			if target == first || target == second {
				want[i] = Result{Target: target, Err: startedErr}
			}
		}
		assertRunResults(t, <-done, want)
	})
}

func TestRunReportsNilRepo(t *testing.T) {
	targets := []Target{
		{Name: "missing"},
		{Name: "present", Repo: newTestRepo(t, newTestGit(t))},
	}
	calls := make(chan Target, len(targets))
	got := Run(t.Context(), targets, 1, func(_ context.Context, target Target) error {
		calls <- target
		return nil
	})
	if len(calls) != 1 || <-calls != targets[1] {
		t.Fatal("Run should call the operation only for the present repository")
	}
	assertRunResults(t, got, Results{
		{Target: targets[0], Err: ErrNoRepo},
		{Target: targets[1]},
	})
}

func TestRunEmptyTargets(t *testing.T) {
	got := Run(t.Context(), nil, 2, func(context.Context, Target) error {
		t.Error("Run called the operation without a target")
		return nil
	})
	if len(got) != 0 || got.Err() != nil {
		t.Fatalf("Run = %+v, want empty results", got)
	}
}

func TestResultsErr(t *testing.T) {
	for _, results := range []Results{nil, {{Target: Target{Name: "success"}}}} {
		if err := results.Err(); err != nil {
			t.Fatalf("Results.Err() = %v, want nil", err)
		}
	}

	auth := fmt.Errorf("could not connect\nverify credentials: %w", gitx.ErrAuthRequired)
	changes := &gitx.LocalChangesError{Files: []string{"tracked.txt"}}
	results := Results{
		{Target: Target{Name: "remote"}, Err: auth},
		{Target: Target{Name: "success"}},
		{Target: Target{Name: "local"}, Err: changes},
	}
	wantFailed := []Result{results[0], results[2]}
	assertRunResults(t, results.Failed(), wantFailed)

	err := results.Err()
	var batchErr *Error
	if !errors.As(err, &batchErr) {
		t.Fatalf("Results.Err() = %T, want *Error", err)
	}
	assertRunResults(t, batchErr.Failed, wantFailed)
	if !slices.Equal(batchErr.Unwrap(), []error{auth, changes}) {
		t.Fatalf("Unwrap() = %v, want original errors in input order", batchErr.Unwrap())
	}
	var localErr *gitx.LocalChangesError
	if !errors.Is(err, gitx.ErrAuthRequired) || !errors.As(err, &localErr) || localErr != changes {
		t.Fatalf("aggregated error does not expose original errors: %v", err)
	}
	lines := strings.Split(err.Error(), "\n")
	if len(lines) != 2 ||
		!strings.HasPrefix(lines[0], "remote: ") ||
		!strings.Contains(lines[0], "could not connect") ||
		!strings.Contains(lines[0], "verify credentials") ||
		lines[1] != "local: "+changes.Error() {
		t.Fatalf("Error() = %q, want one complete line per failed target", err)
	}
}

func newRunTargets(t *testing.T, n int) []Target {
	t.Helper()
	git := newTestGit(t)
	targets := make([]Target, n)
	for i := range targets {
		targets[i] = Target{Repo: newTestRepo(t, git), Name: fmt.Sprintf("repo-%d", i+1)}
	}
	return targets
}

func assertRunResults(t *testing.T, got, want []Result) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("results = %+v, want %+v", got, want)
	}
}
