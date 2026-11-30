package gitx

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func assertRefreshCount[T any](t *testing.T, calls chan T, want int) {
	t.Helper()
	synctest.Wait()
	if got := len(calls); got != want {
		t.Fatalf("got %d refreshes, want %d", got, want)
	}
}

func TestSchedulerDebouncesWorkspaceChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan struct{}, 8)
		scheduler := NewScheduler(func(context.Context) { calls <- struct{}{} })
		defer scheduler.Close()

		scheduler.WorkspaceChanged()
		time.Sleep(100 * time.Millisecond)
		scheduler.WorkspaceChanged()
		time.Sleep(299 * time.Millisecond)
		assertRefreshCount(t, calls, 0)
		time.Sleep(time.Millisecond)
		assertRefreshCount(t, calls, 1)
		time.Sleep(time.Second)
		assertRefreshCount(t, calls, 1)
	})
}

func TestSchedulerImmediateRefreshCoversWorkspaceChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan struct{}, 8)
		scheduler := NewScheduler(func(context.Context) { calls <- struct{}{} })
		defer scheduler.Close()

		scheduler.WorkspaceChanged()
		time.Sleep(100 * time.Millisecond)
		scheduler.Focused()
		assertRefreshCount(t, calls, 1)
		time.Sleep(300 * time.Millisecond)
		assertRefreshCount(t, calls, 1)
		scheduler.GitDirChanged()
		assertRefreshCount(t, calls, 2)
	})
}

func TestSchedulerCoalescesReadyRequests(t *testing.T) {
	for _, timerFirst := range []bool{false, true} {
		name := "immediate then timer"
		if timerFirst {
			name = "timer then immediate"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := make(chan struct{}, 8)
				release := make(chan struct{})
				scheduler := NewScheduler(func(ctx context.Context) {
					calls <- struct{}{}
					select {
					case <-release:
					case <-ctx.Done():
					}
				})
				defer scheduler.Close()

				scheduler.Focused()
				assertRefreshCount(t, calls, 1)
				scheduler.WorkspaceChanged()
				if timerFirst {
					time.Sleep(workspaceDebounce)
					synctest.Wait()
				}
				scheduler.GitDirChanged()
				scheduler.Focused()
				time.Sleep(workspaceDebounce)
				assertRefreshCount(t, calls, 1)
				close(release)
				assertRefreshCount(t, calls, 2)
			})
		})
	}
}

func TestSchedulerWorkspaceChangesDuringRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan struct{}, 8)
		release := make(chan struct{})
		scheduler := NewScheduler(func(ctx context.Context) {
			calls <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
			}
		})
		defer scheduler.Close()

		scheduler.Focused()
		assertRefreshCount(t, calls, 1)
		scheduler.WorkspaceChanged()
		close(release)
		time.Sleep(299 * time.Millisecond)
		assertRefreshCount(t, calls, 1)
		time.Sleep(time.Millisecond)
		assertRefreshCount(t, calls, 2)
	})
}

func TestSchedulerClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan context.Context, 8)
		release := make(chan struct{}, 1)
		scheduler := NewScheduler(func(ctx context.Context) {
			calls <- ctx
			<-release
		})
		defer close(release)
		defer scheduler.Close()

		scheduler.Focused()
		assertRefreshCount(t, calls, 1)
		ctx := <-calls
		scheduler.WorkspaceChanged()
		scheduler.GitDirChanged()
		scheduler.Close()
		if err := ctx.Err(); err != context.Canceled {
			t.Fatalf("refresh context error = %v, want canceled", err)
		}
		scheduler.WorkspaceChanged()
		scheduler.Focused()
		scheduler.GitDirChanged()
		release <- struct{}{}
		time.Sleep(time.Second)
		assertRefreshCount(t, calls, 0)
	})
}

func TestSchedulerCloseFromRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan error, 8)
		var scheduler *Scheduler
		scheduler = NewScheduler(func(ctx context.Context) {
			scheduler.Focused()
			scheduler.Close()
			calls <- ctx.Err()
		})
		defer scheduler.Close()

		scheduler.Focused()
		assertRefreshCount(t, calls, 1)
		if err := <-calls; err != context.Canceled {
			t.Fatalf("refresh context error = %v, want canceled", err)
		}
	})
}

func TestSchedulerCloseStopsUnexpiredTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan struct{}, 8)
		scheduler := NewScheduler(func(context.Context) { calls <- struct{}{} })
		scheduler.WorkspaceChanged()
		scheduler.Close()
		time.Sleep(time.Second)
		assertRefreshCount(t, calls, 0)
	})
}
