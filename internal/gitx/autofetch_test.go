package gitx

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const autoFetchTestInterval = time.Minute

func TestAutoFetcherEnableDisable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan struct{}, 8)
		fetcher := NewAutoFetcher(autoFetchTestInterval, func(context.Context) error {
			calls <- struct{}{}
			return nil
		})
		defer fetcher.Close()

		time.Sleep(autoFetchTestInterval)
		assertRefreshCount(t, calls, 0)
		if at, err := fetcher.Last(); !at.IsZero() || err != nil {
			t.Fatalf("initial Last = (%v, %v), want (zero, nil)", at, err)
		}
		fetcher.SetEnabled(true)
		time.Sleep(autoFetchTestInterval - time.Second)
		assertRefreshCount(t, calls, 0)
		fetcher.SetEnabled(true)
		time.Sleep(time.Second)
		assertRefreshCount(t, calls, 1)
		if at, err := fetcher.Last(); !at.Equal(time.Now()) || err != nil {
			t.Fatalf("Last = (%v, %v), want (%v, nil)", at, err, time.Now())
		}

		fetcher.SetEnabled(false)
		time.Sleep(time.Second)
		fetcher.SetEnabled(true)
		time.Sleep(autoFetchTestInterval - time.Second)
		assertRefreshCount(t, calls, 1)
		time.Sleep(time.Second)
		assertRefreshCount(t, calls, 2)

		fetcher.SetEnabled(false)
		time.Sleep(autoFetchTestInterval)
		assertRefreshCount(t, calls, 2)
		fetcher.SetEnabled(true)
		assertRefreshCount(t, calls, 3)
		time.Sleep(autoFetchTestInterval)
		assertRefreshCount(t, calls, 4)
	})
}

func TestAutoFetcherPauseResume(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan struct{}, 8)
		fetcher := NewAutoFetcher(autoFetchTestInterval, func(context.Context) error {
			calls <- struct{}{}
			return nil
		})
		defer fetcher.Close()

		fetcher.Pause()
		fetcher.SetEnabled(true)
		time.Sleep(autoFetchTestInterval / 2)
		fetcher.Resume()
		assertRefreshCount(t, calls, 0)
		time.Sleep(autoFetchTestInterval/2 - time.Second)
		assertRefreshCount(t, calls, 0)
		time.Sleep(time.Second)
		assertRefreshCount(t, calls, 1)

		fetcher.Pause()
		fetcher.Pause()
		time.Sleep(autoFetchTestInterval)
		assertRefreshCount(t, calls, 1)
		fetcher.Resume()
		time.Sleep(2 * autoFetchTestInterval)
		assertRefreshCount(t, calls, 1)
		fetcher.Resume()
		fetcher.Resume()
		assertRefreshCount(t, calls, 2)
		time.Sleep(autoFetchTestInterval - time.Second)
		assertRefreshCount(t, calls, 2)
		time.Sleep(time.Second)
		assertRefreshCount(t, calls, 3)
	})
}

func TestAutoFetcherFailureWaitsFullInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		attempts := make(chan struct{}, 8)
		finish := make(chan error)
		fetcher := NewAutoFetcher(autoFetchTestInterval, func(ctx context.Context) error {
			attempts <- struct{}{}
			select {
			case err := <-finish:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		defer fetcher.Close()

		fetcher.SetEnabled(true)
		time.Sleep(3 * autoFetchTestInterval)
		assertRefreshCount(t, attempts, 1)
		if at, err := fetcher.Last(); !at.IsZero() || err != nil {
			t.Fatalf("Last during first fetch = (%v, %v), want (zero, nil)", at, err)
		}
		failure := errors.New("fetch failed")
		finish <- failure
		synctest.Wait()
		failedAt := time.Now()
		if at, err := fetcher.Last(); !at.Equal(failedAt) || err != failure {
			t.Fatalf("Last = (%v, %v), want (%v, %v)", at, err, failedAt, failure)
		}
		time.Sleep(autoFetchTestInterval - time.Second)
		assertRefreshCount(t, attempts, 1)
		time.Sleep(time.Second)
		assertRefreshCount(t, attempts, 2)
		finish <- nil
		synctest.Wait()
		if at, err := fetcher.Last(); !at.Equal(time.Now()) || err != nil {
			t.Fatalf("Last = (%v, %v), want (%v, nil)", at, err, time.Now())
		}
	})
}

func TestAutoFetcherDisableCancelsAndSerializesFetches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan context.Context, 8)
		finish := make(chan struct{})
		fetcher := NewAutoFetcher(autoFetchTestInterval, func(ctx context.Context) error {
			calls <- ctx
			<-ctx.Done()
			<-finish
			return ctx.Err()
		})
		defer fetcher.Close()
		defer close(finish)

		fetcher.SetEnabled(true)
		time.Sleep(autoFetchTestInterval)
		assertRefreshCount(t, calls, 1)
		ctx := <-calls
		fetcher.SetEnabled(false)
		if err := ctx.Err(); err != context.Canceled {
			t.Fatalf("fetch context error = %v, want canceled", err)
		}
		fetcher.SetEnabled(true)
		time.Sleep(2 * autoFetchTestInterval)
		assertRefreshCount(t, calls, 0)
		finish <- struct{}{}
		synctest.Wait()
		if at, err := fetcher.Last(); !at.Equal(time.Now()) || err != context.Canceled {
			t.Fatalf("Last = (%v, %v), want (%v, canceled)", at, err, time.Now())
		}
		time.Sleep(autoFetchTestInterval)
		assertRefreshCount(t, calls, 1)
	})
}

func TestAutoFetcherClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan struct{}, 8)
		finish := make(chan struct{}, 1)
		fetcher := NewAutoFetcher(autoFetchTestInterval, func(ctx context.Context) error {
			calls <- struct{}{}
			<-ctx.Done()
			<-finish
			return ctx.Err()
		})
		defer fetcher.Close()
		defer close(finish)

		fetcher.SetEnabled(true)
		time.Sleep(autoFetchTestInterval)
		assertRefreshCount(t, calls, 1)

		closed := make(chan struct{}, 1)
		var controls sync.WaitGroup
		controls.Go(func() {
			fetcher.Close()
			closed <- struct{}{}
		})
		controls.Go(func() {
			fetcher.Pause()
			fetcher.SetEnabled(false)
			fetcher.Resume()
			fetcher.Last()
			fetcher.SetEnabled(true)
		})
		synctest.Wait()
		select {
		case <-closed:
			t.Fatal("Close returned before the in-progress fetch completed")
		default:
		}
		finish <- struct{}{}
		fetcher.Close()
		controls.Wait()
		if at, err := fetcher.Last(); at.IsZero() || err != context.Canceled {
			t.Fatalf("Last after Close = (%v, %v), want a completion time and canceled", at, err)
		}
		fetcher.SetEnabled(true)
		time.Sleep(2 * autoFetchTestInterval)
		assertRefreshCount(t, calls, 1)
	})
}

func TestAutoFetcherCloseStopsScheduledFetch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan struct{}, 8)
		fetcher := NewAutoFetcher(autoFetchTestInterval, func(context.Context) error {
			calls <- struct{}{}
			return nil
		})
		fetcher.SetEnabled(true)
		synctest.Wait()
		fetcher.Close()
		time.Sleep(2 * autoFetchTestInterval)
		assertRefreshCount(t, calls, 0)
	})
}

func TestNewAutoFetcherRejectsInvalidArguments(t *testing.T) {
	for _, tt := range []struct {
		name     string
		interval time.Duration
		fetch    func(context.Context) error
	}{
		{"zero interval", 0, func(context.Context) error { return nil }},
		{"negative interval", -time.Second, func(context.Context) error { return nil }},
		{"nil callback", autoFetchTestInterval, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("NewAutoFetcher did not panic")
				}
			}()
			NewAutoFetcher(tt.interval, tt.fetch)
		})
	}
}
