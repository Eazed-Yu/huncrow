package gitmulti

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/gitx"
)

func TestCommit(t *testing.T) {
	git := newTestGit(t)
	targets, traces := newTracedCommitTargets(t, git)
	var before []string
	for _, target := range targets {
		before = append(before, commitSharedFile(t, git, target.Repo, "base\n"))
	}
	for _, target := range []Target{targets[0], targets[2]} {
		writeTestFile(t, filepath.Join(target.Repo.Root(), sharedFile), "staged change\n", 0o644)
		testGit(t, git, target.Repo.Root(), "add", "--", sharedFile)
	}
	started, release := blockCommitHook(t, targets[0].Repo)

	const message = "Batch commit message"
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	done := make(chan Results, 1)
	go func() { done <- Commit(ctx, targets, message, gitx.CommitOptions{Signoff: true}) }()
	waitForCommitHook(t, ctx, started, done)
	// Keep the first process alive long enough for an incorrectly scheduled
	// second process to emit its start event, without waiting for its hook.
	select {
	case <-time.After(200 * time.Millisecond):
	case results := <-done:
		t.Fatalf("Commit returned while the first pre-commit hook was blocked: %v", results)
	}
	release()
	results := <-done
	checkCommitResults(t, targets, results)
	checkCommitOrder(t, targets, traces)
	for i, target := range targets[:2] {
		if head := testGit(t, git, target.Repo.Root(), "rev-parse", "HEAD"); head != before[i] {
			t.Errorf("%s HEAD = %s, want %s", target.Name, head, before[i])
		}
	}
	if parent := testGit(t, git, targets[2].Repo.Root(), "rev-parse", "HEAD^"); parent != before[2] {
		t.Errorf("success HEAD parent = %s, want %s", parent, before[2])
	}
	want := message + "\n\nSigned-off-by: Gitmulti Author <gitmulti@example.test>"
	if got := testGit(t, git, targets[2].Repo.Root(), "log", "-1", "--format=%B"); got != want {
		t.Errorf("success commit message = %q, want %q", got, want)
	}
}

func checkCommitResults(t *testing.T, targets []Target, results Results) {
	t.Helper()
	checkResultTargets(t, targets, results)
	for i, want := range []string{"test hook rejected commit", "nothing to commit"} {
		if err := results[i].Err; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Commit %q = %v, want %q", targets[i].Name, err, want)
		}
	}
	if err := results[2].Err; err != nil {
		t.Errorf("Commit %q = %v", targets[2].Name, err)
	}
}

func TestCommitCancellation(t *testing.T) {
	git := newTestGit(t)
	targets := []Target{
		{Repo: newTestRepo(t, git), Name: "started"},
		{Repo: newTestRepo(t, git), Name: "pending"},
	}
	started, release := blockCommitHook(t, targets[0].Repo)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	done := make(chan Results, 1)
	go func() { done <- Commit(ctx, targets, "cancelled batch", gitx.CommitOptions{AllowEmpty: true}) }()
	waitForCommitHook(t, ctx, started, done)
	cancel()
	release()
	results := <-done
	if len(results) != 2 || results[0].Target != targets[0] || results[0].Skipped || results[0].Err == nil ||
		results[1].Target != targets[1] || !results[1].Skipped || !errors.Is(results[1].Err, context.Canceled) {
		t.Fatalf("Commit cancellation = %+v", results)
	}
	if _, err := targets[1].Repo.LastCommit(t.Context()); !errors.Is(err, gitx.ErrNoCommits) {
		t.Errorf("pending repository's LastCommit = %v, want ErrNoCommits", err)
	}
}

func blockCommitHook(t *testing.T, repo *gitx.Repo) (string, func()) {
	t.Helper()
	installTestHook(t, repo, "pre-commit", `: > .git/test-hook-started
while [ -d .git ] && [ ! -f .git/test-hook-release ]; do sleep 0.02; done
echo 'test hook rejected commit' >&2
exit 1
`)
	release := func() { writeTestFile(t, filepath.Join(repo.GitDir(), "test-hook-release"), "", 0o644) }
	t.Cleanup(release)
	return filepath.Join(repo.GitDir(), "test-hook-started"), release
}

func checkCommitOrder(t *testing.T, targets []Target, traces []string) {
	t.Helper()
	var previousExit time.Time
	for i, path := range traces {
		start, exit := readCommitTrace(t, path)
		if start.Before(previousExit) {
			t.Errorf("%s started before previous Git process exited (%s < %s)", targets[i].Name, start, previousExit)
		}
		previousExit = exit
	}
}

func waitForCommitHook(t *testing.T, ctx context.Context, started string, done <-chan Results) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(started); err == nil {
			return
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case results := <-done:
			t.Fatalf("Commit returned before reaching its pre-commit hook: %v", results)
		case <-ctx.Done():
			t.Fatalf("pre-commit hook did not start: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}

func TestFetch(t *testing.T) {
	git := newTestGit(t)
	first, second := newTestRemote(t, git, "alpha"), newTestRemote(t, git, "beta")
	targets := []Target{{Repo: first.local, Name: "first"}, {Repo: second.local, Name: "second"}}
	checkTrackingRef(t, git, first, first.before)
	checkTrackingRef(t, git, second, second.before)
	var reports []fetchProgress
	count := 0
	results := Fetch(t.Context(), targets, gitx.RemoteOptions{}, 2, func(target Target, line string) {
		count++ // Intentionally non-atomic: the race detector verifies callback serialization.
		reports = append(reports, fetchProgress{target, line})
	})
	checkResultTargets(t, targets, results)
	if err := results.Err(); err != nil {
		t.Fatal(err)
	}
	if count != len(reports) {
		t.Fatalf("fetch progress counter = %d, recorded %d calls", count, len(reports))
	}
	checkFetchProgress(t, targets, first.branch, second.branch, reports)
	checkTrackingRef(t, git, first, first.after)
	checkTrackingRef(t, git, second, second.after)

	// Put the broken remote first so the valid fetch must still be attempted.
	targets[0], targets[1] = targets[1], targets[0]
	missing := filepath.Join(t.TempDir(), "missing.git")
	testGit(t, git, second.local.Root(), "remote", "set-url", "origin", missing)
	latest := first.pushChange(t, git, "another remote change\n")
	results = Fetch(t.Context(), targets, gitx.RemoteOptions{}, 1, nil)
	checkResultTargets(t, targets, results)
	if results[0].Err == nil || !strings.Contains(results[0].Err.Error(), "missing.git") || results[1].Err != nil {
		t.Fatalf("Fetch with a missing remote = %+v", results)
	}
	checkTrackingRef(t, git, second, second.after)
	checkTrackingRef(t, git, first, latest)
}

type fetchProgress struct {
	target Target
	line   string
}

func checkFetchProgress(t *testing.T, targets []Target, first, second string, reports []fetchProgress) {
	t.Helper()
	want := map[string]Target{"origin/" + first: targets[0], "origin/" + second: targets[1]}
	for _, report := range reports {
		if !slices.Contains(targets, report.target) {
			t.Errorf("unexpected progress target %+v for %q", report.target, report.line)
		}
		for ref, target := range want {
			if strings.HasSuffix(report.line, "-> "+ref) {
				if report.target != target {
					t.Errorf("progress %q reported by %+v, want %+v", report.line, report.target, target)
				}
				delete(want, ref)
			}
		}
	}
	if len(want) != 0 {
		t.Errorf("progress missing remote tracking updates for %v; reports: %+v", want, reports)
	}
}

func checkTrackingRef(t *testing.T, git gitx.Git, f remoteFixture, want string) {
	t.Helper()
	ref := "refs/remotes/origin/" + f.branch
	if got := testGit(t, git, f.local.Root(), "rev-parse", ref); got != want {
		t.Errorf("%s = %s, want %s", ref, got, want)
	}
}

func TestUpdate(t *testing.T) {
	git := newTestGit(t)
	dirty, clean := newTestRemote(t, git, "dirty"), newTestRemote(t, git, "clean")
	targets := []Target{{Repo: dirty.local, Name: "dirty"}, {Repo: clean.local, Name: "clean"}}
	file := filepath.Join(dirty.local.Root(), sharedFile)
	const work = "uncommitted local work\n"
	writeTestFile(t, file, work, 0o644)
	results := Update(t.Context(), targets, gitx.UpdateOptions{Method: gitx.UpdateFastForward}, 2, nil)
	if len(results) != 2 {
		t.Fatalf("Update results = %+v, want two results", results)
	}
	checkResultTargets(t, targets, Results{results[0].Result, results[1].Result})

	var changes *gitx.LocalChangesError
	if err := results[0].Err; !errors.Is(err, gitx.ErrLocalChanges) || !errors.As(err, &changes) || !slices.Equal(changes.Files, []string{sharedFile}) {
		t.Errorf("dirty Update = %v, want LocalChangesError for %s", err, sharedFile)
	}
	if want := (gitx.UpdateResult{Before: dirty.before, After: dirty.before}); results[0].Range != want {
		t.Errorf("dirty Update range = %+v, want %+v", results[0].Range, want)
	}
	if contents, err := os.ReadFile(file); err != nil || string(contents) != work {
		t.Errorf("working tree after refused Update = %q, %v", contents, err)
	}

	want := gitx.UpdateResult{Before: clean.before, After: clean.after}
	if results[1].Err != nil || results[1].Range != want || results[1].Range.Before == results[1].Range.After {
		t.Errorf("clean Update = %+v, want range %+v", results[1], want)
	}
	if got := testGit(t, git, clean.local.Root(), "rev-parse", "HEAD"); got != clean.after {
		t.Errorf("clean HEAD = %s, want %s", got, clean.after)
	}
}

func checkResultTargets(t *testing.T, targets []Target, results Results) {
	t.Helper()
	if len(results) != len(targets) {
		t.Fatalf("got %d results for %d targets", len(results), len(targets))
	}
	for i, target := range targets {
		if results[i].Target != target || results[i].Skipped {
			t.Errorf("result %d = %+v, want a started result for %+v", i, results[i], target)
		}
	}
}
