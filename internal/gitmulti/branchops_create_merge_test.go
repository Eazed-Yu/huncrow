package gitmulti

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Licoy/huncrow/internal/gitx"
)

func TestCreateBranchAllPrecheck(t *testing.T) {
	git := newTestGit(t)
	targets := newBranchTargets(t, git, "ready", "existing")
	testGit(t, git, targets[1].Repo.Root(), "branch", "batch")
	targets = append(targets, Target{Name: "unborn", Repo: newTestRepo(t, git)})

	result := CreateBranchAll(t.Context(), targets, "batch", true)
	if result.Precheck == nil || len(result.Precheck.Problems) != 2 {
		t.Fatalf("create precheck = %+v", result)
	}
	if p := result.Precheck.Problems[0]; p.Target != targets[1] || p.Kind != ProblemBranchExists {
		t.Errorf("existing branch problem = %+v", p)
	}
	if p := result.Precheck.Problems[1]; p.Target != targets[2] || p.Kind != ProblemError ||
		!errors.Is(p.Err, gitx.ErrNoCommits) || !errors.Is(result.Err(), gitx.ErrNoCommits) {
		t.Errorf("unborn branch problem = %+v, batch error = %v", p, result.Err())
	}
	assertBatchFinals(t, git, targets, result, "main", "main", "main")
	assertLocalBranches(t, git, targets[0].Repo, "main")
}

func TestCreateBranchAllFromEachDirtyHead(t *testing.T) {
	git := newTestGit(t)
	targets := newBranchTargets(t, git, "first", "second")
	for _, target := range targets {
		writeTestFile(t, filepath.Join(target.Repo.Root(), sharedFile), "local edits\n", 0o644)
	}
	result := CreateBranchAll(t.Context(), targets, "batch", false)
	if err := result.Err(); err != nil {
		t.Fatal(err)
	}
	assertBatchFinals(t, git, targets, result, "main", "main")
	for _, target := range targets {
		dir := target.Repo.Root()
		head := testGit(t, git, dir, "rev-parse", "HEAD")
		if tip := testGit(t, git, dir, "rev-parse", "refs/heads/batch"); tip != head {
			t.Errorf("branch tip in %s = %s, want %s", target.Name, tip, head)
		}
		if work := testGit(t, git, dir, "status", "--porcelain"); work != "M "+sharedFile {
			t.Errorf("working tree in %s = %q", target.Name, work)
		}
	}
}

func TestCreateBranchAllRollback(t *testing.T) {
	for _, checkout := range []bool{false, true} {
		t.Run(fmt.Sprint(checkout), func(t *testing.T) {
			git := newTestGit(t)
			targets := newBranchTargets(t, git, "first", "locked", "pending")
			testGit(t, git, targets[0].Repo.Root(), "branch", "preexisting")
			lockBatchBranch(t, targets[1].Repo)

			result := CreateBranchAll(t.Context(), targets, "batch", checkout)
			assertBatchFinals(t, git, targets, result, "main", "main", "main")
			if result.Precheck != nil || !result.Repos[0].RolledBack || result.Repos[0].RollbackErr != nil ||
				!errors.Is(result.Repos[1].Err, gitx.ErrLocked) || !result.Repos[2].Skipped {
				t.Fatalf("create rollback = %+v, precheck = %+v", result.Repos, result.Precheck)
			}
			assertLocalBranches(t, git, targets[0].Repo, "main", "preexisting")
			assertLocalBranches(t, git, targets[1].Repo, "main")
			assertLocalBranches(t, git, targets[2].Repo, "main")
		})
	}
}

func TestCreateBranchAllKeepsMovedBranchOnRollback(t *testing.T) {
	git := newTestGit(t)
	targets := newBranchTargets(t, git, "first", "advanced", "locked")
	repo := targets[1].Repo
	installTestHook(t, repo, "post-checkout", `if [ "$(git branch --show-current)" = batch ]; then
  git commit --allow-empty -m 'Preserve this commit'
fi
`)
	lockBatchBranch(t, targets[2].Repo)

	result := CreateBranchAll(t.Context(), targets, "batch", true)
	assertBatchFinals(t, git, targets, result, "main", "main", "main")
	if result.Precheck != nil || !result.Repos[0].RolledBack || result.Repos[1].RolledBack ||
		result.Repos[1].Err != nil || result.Repos[1].RollbackErr == nil || !errors.Is(result.Err(), result.Repos[1].RollbackErr) ||
		!errors.Is(result.Repos[2].Err, gitx.ErrLocked) {
		t.Fatalf("advanced branch rollback = %+v, batch error = %v", result.Repos, result.Err())
	}
	assertLocalBranches(t, git, targets[0].Repo, "main")
	assertLocalBranches(t, git, repo, "batch", "main")
	if subject := testGit(t, git, repo.Root(), "log", "-1", "--format=%s", "batch"); subject != "Preserve this commit" {
		t.Errorf("advanced branch commit = %q", subject)
	}
}

func TestMergeAllContinuesAfterConflict(t *testing.T) {
	git := newTestGit(t)
	targets := newBranchTargets(t, git, "conflict", "clean", "missing")
	conflict, clean := targets[0].Repo, targets[1].Repo
	for _, repo := range []*gitx.Repo{conflict, clean} {
		testGit(t, git, repo.Root(), "switch", "-c", "topic")
		commitSharedFile(t, git, repo, "topic edits\n")
		testGit(t, git, repo.Root(), "switch", "main")
	}
	before := commitSharedFile(t, git, conflict, "conflicting main edits\n")
	result := MergeAll(t.Context(), targets, "topic", gitx.MergeOptions{})
	if result.Precheck == nil || len(result.Precheck.Problems) != 1 ||
		result.Precheck.Problems[0].Target != targets[2] || result.Precheck.Problems[0].Kind != ProblemMissingBranch {
		t.Fatalf("merge precheck = %+v", result)
	}
	if head, tip := testGit(t, git, clean.Root(), "rev-parse", "HEAD"), testGit(t, git, clean.Root(), "rev-parse", "topic"); head == tip {
		t.Fatal("precheck allowed a fast-forward")
	}

	targets = targets[:2]
	result = MergeAll(t.Context(), targets, "topic", gitx.MergeOptions{})
	assertBatchFinals(t, git, targets, result, "main", "main")
	var batchErr *Error
	if result.Precheck != nil || !errors.Is(result.Repos[0].Err, gitx.ErrConflicts) || !errors.Is(result.Err(), gitx.ErrConflicts) ||
		!errors.As(result.Err(), &batchErr) || len(batchErr.Failed) != 1 ||
		result.Repos[0].RolledBack || result.Repos[1].Err != nil || result.Repos[1].Skipped {
		t.Errorf("merge outcomes = %+v, batch error = %v", result.Repos, result.Err())
	}
	operation, err := conflict.Operation(t.Context())
	if err != nil || operation.Kind != gitx.OpMerge {
		t.Errorf("conflict repository operation = %+v, %v", operation, err)
	}
	if head := testGit(t, git, conflict.Root(), "rev-parse", "HEAD"); head != before {
		t.Errorf("conflict HEAD = %s, want %s", head, before)
	}
	if tip, head := testGit(t, git, clean.Root(), "rev-parse", "topic"), testGit(t, git, clean.Root(), "rev-parse", "HEAD"); tip != head {
		t.Errorf("clean HEAD = %s, want %s", head, tip)
	}
	result = CheckoutAll(t.Context(), targets, "topic")
	if result.Precheck == nil || len(result.Precheck.Problems) != 1 ||
		result.Precheck.Problems[0].Target != targets[0] || result.Precheck.Problems[0].Kind != ProblemOperation {
		t.Errorf("ongoing conflict was not reported as an operation: %+v", result)
	}
}

func TestBranchDirtyPathsCap(t *testing.T) {
	files := []gitx.FileStatus{{Path: "untracked", Index: '?'}}
	var want []string
	for i := range 23 {
		path := fmt.Sprintf("tracked-%d", i)
		files = append(files, gitx.FileStatus{Path: path, Index: 'M'})
		if i < 20 {
			want = append(want, path)
		}
	}
	if got := dirtyPaths(files); !slices.Equal(got, want) {
		t.Errorf("dirty paths = %v, want %v", got, want)
	}
}

func lockBatchBranch(t *testing.T, repo *gitx.Repo) {
	t.Helper()
	writeTestFile(t, filepath.Join(repo.GitDir(), "refs", "heads", "batch.lock"), "", 0o644)
}

func assertLocalBranches(t *testing.T, git gitx.Git, repo *gitx.Repo, want ...string) {
	t.Helper()
	out := testGit(t, git, repo.Root(), "for-each-ref", "--format=%(refname:short)", "--", "refs/heads")
	if got := strings.Split(out, "\n"); !slices.Equal(got, want) {
		t.Errorf("local branches = %q, want %v", out, want)
	}
}
