// Package gitmulti runs one Git operation across several repositories,
// collecting each repository's outcome instead of stopping at the first failure.
package gitmulti

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/Licoy/huncrow/internal/gitx"
)

// ErrNoRepo reports that a target has no repository.
var ErrNoRepo = errors.New("gitmulti: target has no repository")

// Target is one repository taking part in a batch. Name identifies it to the
// user in errors. A Target can be shared by value between goroutines.
type Target struct {
	Repo *gitx.Repo
	Name string
}

// Result is one target's outcome. Err is nil on success. Skipped means the
// operation did not start. Run skips when the context ends and sets Err to
// ctx.Err(). Branch batches and pushes may also skip after a failed precheck
// or earlier operation.
// A Result can be shared by value. Treat its error as read-only when shared.
type Result struct {
	Target  Target
	Err     error
	Skipped bool
}

// Results are in the order of the given targets. A Results value can be
// shared between goroutines for read-only use.
type Results []Result

// Failed returns the results whose Err is not nil, in order.
func (rs Results) Failed() []Result {
	var failed []Result
	for _, r := range rs {
		if r.Err != nil {
			failed = append(failed, r)
		}
	}
	return failed
}

// Err returns nil when every target succeeded, otherwise an *Error.
func (rs Results) Err() error {
	if failed := rs.Failed(); len(failed) != 0 {
		return &Error{Failed: failed}
	}
	return nil
}

// Error lists the targets that failed. errors.Is and errors.As can see each
// target's error. An Error can be shared between goroutines for read-only use.
type Error struct{ Failed []Result }

// Error reports one line per failed target, replacing line breaks with spaces.
func (e *Error) Error() string {
	line := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")
	lines := make([]string, 0, len(e.Failed))
	for _, r := range e.Failed {
		if r.Err != nil {
			lines = append(lines, line.Replace(r.Target.Name+": "+r.Err.Error()))
		}
	}
	return strings.Join(lines, "\n")
}

// Unwrap returns the original errors, in target order.
func (e *Error) Unwrap() []error {
	errs := make([]error, 0, len(e.Failed))
	for _, r := range e.Failed {
		if r.Err != nil {
			errs = append(errs, r.Err)
		}
	}
	return errs
}

// Progress receives one progress line for a target. Calls within one batch
// are serialized. If shared across concurrent batches, Progress must be safe
// for concurrent use. It should return promptly and must not run Git on the
// target's repository because it can run under the repository's write lock.
type Progress func(t Target, line string)

// Run calls fn for every target, at most limit at a time (values below one
// mean one), and waits for all started calls to return. Each call receives a
// context derived from ctx. Failures are collected and targets not started
// when ctx ends are skipped. Run can be called from any goroutine. Keep the
// input slice unchanged during the call and make fn safe for concurrent use
// when limit exceeds one.
func Run(ctx context.Context, targets []Target, limit int, fn func(context.Context, Target) error) Results {
	return run(ctx, targets, limit, func(ctx context.Context, _ int, t Target) error {
		return fn(ctx, t)
	})
}

func run(ctx context.Context, targets []Target, limit int, fn func(context.Context, int, Target) error) Results {
	results := make(Results, len(targets))
	if len(targets) == 0 {
		return results
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	runTarget := func(i int) {
		target := targets[i]
		result := Result{Target: target, Err: ErrNoRepo}
		if err := ctx.Err(); err != nil {
			result.Err, result.Skipped = err, true
		} else if target.Repo != nil {
			result.Err = fn(ctx, i, target)
		}
		results[i] = result
	}
	limit = min(max(limit, 1), len(targets))
	if limit == 1 {
		for i := range targets {
			runTarget(i)
		}
		return results
	}

	jobs := make(chan int)
	var workers sync.WaitGroup
	for range limit {
		workers.Go(func() {
			for i := range jobs {
				runTarget(i)
			}
		})
	}
	for i := range targets {
		jobs <- i
	}
	close(jobs)
	workers.Wait()
	return results
}

// Commit applies the same message and options to each target in order, one
// at a time. A failure does not stop later commits. Commit can be called from
// any goroutine. Keep targets unchanged while the call is in progress.
func Commit(ctx context.Context, targets []Target, msg string, o gitx.CommitOptions) Results {
	return Run(ctx, targets, 1, func(ctx context.Context, t Target) error {
		return t.Repo.Commit(ctx, msg, o)
	})
}

// Fetch fetches every target with the given concurrency limit. It can be
// called from any goroutine. Keep targets unchanged during the call.
func Fetch(ctx context.Context, targets []Target, o gitx.RemoteOptions, limit int, progress Progress) Results {
	var mu sync.Mutex
	return Run(ctx, targets, limit, func(ctx context.Context, t Target) error {
		return t.Repo.Fetch(ctx, o, boundProgress(&mu, progress, t))
	})
}

// UpdateResult is one target's update outcome, with the HEAD range it saw.
// It can be shared by value between goroutines, with its error read-only.
type UpdateResult struct {
	Result
	Range gitx.UpdateResult
}

// Update updates every target from its upstream with the given concurrency
// limit. It can be called from any goroutine. Keep targets unchanged during
// the call and treat the returned slice as read-only when sharing it.
func Update(ctx context.Context, targets []Target, o gitx.UpdateOptions, limit int, progress Progress) []UpdateResult {
	updates := make([]UpdateResult, len(targets))
	var mu sync.Mutex
	results := run(ctx, targets, limit, func(ctx context.Context, i int, t Target) error {
		head, err := t.Repo.Update(ctx, o, boundProgress(&mu, progress, t))
		updates[i].Range = head
		return err
	})
	for i, result := range results {
		updates[i].Result = result
	}
	return updates
}

func boundProgress(mu *sync.Mutex, progress Progress, t Target) func(string) {
	if progress == nil {
		return nil
	}
	return func(line string) {
		mu.Lock()
		defer mu.Unlock()
		progress(t, line)
	}
}
