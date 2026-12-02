package gitmulti

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/gitx"
)

func TestCheckoutAllLocalAndTrackingBranches(t *testing.T) {
	git := newTestGit(t)
	targets := newBranchTargets(t, git, "local", "tracking")
	first, second := targets[0].Repo.Root(), targets[1].Repo.Root()
	testGit(t, git, first, "branch", "topic")
	addBranchRemote(t, git, second, "office/upstream")
	testGit(t, git, second, "push", "office/upstream", "HEAD:refs/heads/topic")
	untracked := filepath.Join(first, "untracked.txt")
	writeTestFile(t, untracked, "keep me", 0o644)

	result := CheckoutAll(t.Context(), targets, "topic")
	if err := result.Err(); err != nil {
		t.Fatal(err)
	}
	assertBatchFinals(t, git, targets, result, "topic", "topic")
	if tracking := testGit(t, git, second, "rev-parse", "--abbrev-ref", "topic@{upstream}"); tracking != "office/upstream/topic" {
		t.Errorf("tracking branch = %s, want office/upstream/topic", tracking)
	}
	if data, err := os.ReadFile(untracked); err != nil || string(data) != "keep me" {
		t.Errorf("untracked file = %q, %v", data, err)
	}
}

func TestCheckoutAllPrecheck(t *testing.T) {
	git := newTestGit(t)
	targets := newBranchTargets(t, git, "dirty", "missing", "ready")
	dirty, ready := targets[0].Repo.Root(), targets[2].Repo.Root()
	testGit(t, git, dirty, "branch", "topic")
	testGit(t, git, ready, "branch", "topic")
	writeTestFile(t, filepath.Join(dirty, sharedFile), "staged changes", 0o644)
	testGit(t, git, dirty, "add", "--", sharedFile)

	result := CheckoutAll(t.Context(), targets, "topic")
	var precheck *PrecheckError
	if !errors.As(result.Err(), &precheck) || len(precheck.Problems) != 2 {
		t.Fatalf("precheck = %+v, error = %v", result.Precheck, result.Err())
	}
	if got := precheck.Problems[0]; got.Target != targets[0] || got.Kind != ProblemDirty || !slices.Equal(got.Paths, []string{sharedFile}) {
		t.Errorf("dirty problem = %+v", got)
	}
	if got := precheck.Problems[1]; got.Target != targets[1] || got.Kind != ProblemMissingBranch {
		t.Errorf("missing problem = %+v", got)
	}
	assertBatchFinals(t, git, targets, result, "main", "main", "main")
	for _, outcome := range result.Repos {
		if !outcome.Skipped || outcome.RolledBack {
			t.Errorf("precheck outcome = %+v", outcome)
		}
	}
}

func TestCheckoutAllWithSubmoduleUntrackedFiles(t *testing.T) {
	git := newTestGit(t)
	targets := newBranchTargets(t, git, "parent")
	parent, child := targets[0].Repo, newTestRepo(t, git)
	commitSharedFile(t, git, child, "submodule base\n")
	const path = "deps/child"
	testGit(t, git, parent.Root(), "-c", "protocol.file.allow=always", "submodule", "add", "--", child.Root(), path)
	testGit(t, git, parent.Root(), "commit", "-m", "Add child")
	testGit(t, git, parent.Root(), "branch", "topic")
	subDir := filepath.Join(parent.Root(), filepath.FromSlash(path))
	writeTestFile(t, filepath.Join(subDir, "untracked.txt"), "untracked", 0o644)
	result := CheckoutAll(t.Context(), targets, "topic")
	if err := result.Err(); err != nil {
		t.Fatal(err)
	}
	assertBatchFinals(t, git, targets, result, "topic")

	testGit(t, git, subDir, "-c", "user.name=Gitmulti Author", "-c", "user.email=gitmulti@example.test",
		"commit", "--allow-empty", "-m", "Move submodule")
	testGit(t, git, parent.Root(), "add", "--", path)
	result = CheckoutAll(t.Context(), targets, "main")
	if result.Precheck == nil || len(result.Precheck.Problems) != 1 {
		t.Fatalf("staged gitlink precheck = %+v", result)
	}
	if problem := result.Precheck.Problems[0]; problem.Kind != ProblemDirty || !slices.Equal(problem.Paths, []string{path}) {
		t.Errorf("staged gitlink problem = %+v", problem)
	}
	assertBatchFinals(t, git, targets, result, "topic")
}

func TestCheckoutAllRollback(t *testing.T) {
	for _, original := range []string{"attached", "detached", "unborn"} {
		t.Run(original, func(t *testing.T) {
			git := newTestGit(t)
			targets := newBranchTargets(t, git, "first", "failed", "pending")
			for _, target := range targets {
				addCheckoutTopic(t, git, target.Repo.Root())
			}
			first := targets[0].Repo.Root()
			head := testGit(t, git, first, "rev-parse", "HEAD")
			want := "main"
			switch original {
			case "attached":
				addBranchRemote(t, git, first, "origin")
				testGit(t, git, first, "push", "origin", "topic:refs/heads/topic")
				testGit(t, git, first, "branch", "-D", "topic")
			case "detached":
				testGit(t, git, first, "switch", "--detach")
				want = testGit(t, git, first, "rev-parse", "--short", "HEAD")
			case "unborn":
				testGit(t, git, first, "symbolic-ref", "HEAD", "refs/heads/unborn")
				// Present the empty index a genuinely unborn branch has.
				testGit(t, git, first, "rm", "--cached", "--", sharedFile)
				if err := os.Remove(filepath.Join(first, sharedFile)); err != nil {
					t.Fatal(err)
				}
				want = "topic"
			}
			writeTestFile(t, filepath.Join(targets[1].Repo.Root(), "topic.txt"), "local file", 0o644)

			result := CheckoutAll(t.Context(), targets, "topic")
			assertBatchFinals(t, git, targets, result, want, "main", "main")
			if result.Precheck != nil || !result.Repos[2].Skipped {
				t.Fatalf("outcomes = %+v, precheck = %+v", result.Repos, result.Precheck)
			}
			var changes *gitx.LocalChangesError
			if !errors.As(result.Repos[1].Err, &changes) || !slices.Equal(changes.Files, []string{"topic.txt"}) ||
				!errors.As(result.Err(), &changes) {
				t.Errorf("failure = %v, batch error = %v", result.Repos[1].Err, result.Err())
			}
			restored := result.Repos[0]
			if original == "unborn" {
				if restored.RolledBack || !errors.Is(restored.RollbackErr, gitx.ErrNoCommits) || !errors.Is(result.Err(), gitx.ErrNoCommits) {
					t.Errorf("unborn rollback = %+v, batch error = %v", restored, result.Err())
				}
				return
			}
			if !restored.RolledBack || restored.RollbackErr != nil || restored.Err != nil {
				t.Errorf("rollback = %+v", restored)
			}
			if got := testGit(t, git, first, "rev-parse", "HEAD"); got != head {
				t.Errorf("restored HEAD = %s, want %s", got, head)
			}
			if original == "attached" {
				if upstream := testGit(t, git, first, "rev-parse", "--abbrev-ref", "topic@{upstream}"); upstream != "origin/topic" {
					t.Errorf("created tracking branch upstream = %s", upstream)
				}
			}
		})
	}
}

func TestCheckoutAllCancellationRollsBack(t *testing.T) {
	git := newTestGit(t)
	targets := newBranchTargets(t, git, "first", "running", "pending")
	for _, target := range targets {
		testGit(t, git, target.Repo.Root(), "branch", "topic")
	}
	repo := targets[1].Repo
	installTestHook(t, repo, "post-checkout", `: > .git/batch-started
while [ -d .git ] && [ ! -f .git/batch-release ]; do sleep 0.02; done
`)
	t.Cleanup(func() { writeTestFile(t, filepath.Join(repo.GitDir(), "batch-release"), "", 0o644) })

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	done := make(chan BatchResult, 1)
	go func() { done <- CheckoutAll(ctx, targets, "topic") }()
	waitForCheckoutHook(t, ctx, filepath.Join(repo.GitDir(), "batch-started"), done)
	cancel()
	// Git has already switched the running repository when post-checkout starts.
	result := <-done
	assertBatchFinals(t, git, targets, result, "main", "topic", "main")
	if !result.Repos[0].RolledBack || result.Repos[1].Skipped || !errors.Is(result.Repos[1].Err, context.Canceled) ||
		!result.Repos[2].Skipped || !errors.Is(result.Repos[2].Err, context.Canceled) {
		t.Errorf("cancellation outcomes = %+v", result.Repos)
	}
}

func addCheckoutTopic(t *testing.T, git gitx.Git, dir string) {
	t.Helper()
	testGit(t, git, dir, "switch", "-c", "topic")
	writeTestFile(t, filepath.Join(dir, "topic.txt"), "topic commit", 0o644)
	testGit(t, git, dir, "add", "--", "topic.txt")
	testGit(t, git, dir, "commit", "-m", "Add topic file")
	testGit(t, git, dir, "switch", "main")
}

func assertBatchFinals(t *testing.T, git gitx.Git, targets []Target, result BatchResult, want ...string) {
	t.Helper()
	if len(result.Repos) != len(want) || len(want) != len(targets) {
		t.Fatalf("result count = %d, targets = %d, want %d", len(result.Repos), len(targets), len(want))
	}
	for i, branch := range want {
		outcome := result.Repos[i]
		if outcome.Target != targets[i] || outcome.Final != branch {
			t.Errorf("result %d = %+v, want %s on %s", i, outcome, branch, targets[i].Name)
		}
		current := testGit(t, git, targets[i].Repo.Root(), "branch", "--show-current")
		if current == "" {
			current = testGit(t, git, targets[i].Repo.Root(), "rev-parse", "--short", "HEAD")
		}
		if current != branch {
			t.Errorf("repository %s HEAD = %s, want %s", targets[i].Name, current, branch)
		}
	}
}

func waitForCheckoutHook(t *testing.T, ctx context.Context, started string, done <-chan BatchResult) {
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
		case result := <-done:
			t.Fatalf("checkout exited before the hook blocked: %+v", result)
		case <-ctx.Done():
			t.Fatalf("checkout hook didn't start: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}
