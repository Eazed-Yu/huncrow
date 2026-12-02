package gitx

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestOperationRebase(t *testing.T) {
	for _, backend := range []string{"--merge", "--whitespace=nowarn"} {
		t.Run(backend, func(t *testing.T) {
			repo, fixture := newOperationFixture(t)
			repoGit(t, repo, "checkout", "topic")
			failOperationGit(t, repo, "rebase", backend, "main")
			checkRebaseStep(t, repo, fixture, 1, "topic first")
			if err := repo.Continue(t.Context(), ""); !errors.Is(err, ErrUnresolved) {
				t.Fatalf("continue with unresolved rebase = %v", err)
			}
			resolveOperationTestFile(t, repo, "first.txt")
			assertOperationConflictAgain(t, repo.Continue(t.Context(), "ignored for rebase"))
			checkRebaseStep(t, repo, fixture, 2, "topic second")
			if backend == "--merge" {
				if err := repo.Skip(t.Context()); err != nil {
					t.Fatal(err)
				}
				if commit := readLastCommit(t, repo); commit.Subject != "topic first" || commit.Hash == fixture.first {
					t.Fatalf("HEAD after skipping rebase conflict = %+v", commit)
				}
			} else if err := repo.Abort(t.Context()); err != nil || readLastCommit(t, repo).Hash != fixture.second {
				t.Fatalf("abort rebase = %v", err)
			}
			checkOperation(t, repo, OpNone)
		})
	}
}

func checkRebaseStep(t *testing.T, repo *Repo, fixture operationFixture, step int, subject string) {
	t.Helper()
	op := checkOperation(t, repo, OpRebase)
	if op.Step != step || op.Total != 2 || op.Head != "topic" || op.Subject != subject || op.Stopped ||
		op.Onto != shortOperationTestRef(t, repo, fixture.onto) {
		t.Fatalf("rebase step %d = %+v", step, op)
	}
}

func TestOperationInteractiveRebaseEdit(t *testing.T) {
	repo, _ := newOperationFixture(t)
	putGitFile(t, repo, "edit.txt", "edit\n")
	commitOperationTestFiles(t, repo, "edit subject", "edit.txt")
	options := commandOptions{env: []string{"GIT_SEQUENCE_EDITOR=sed -i.bak '1s/^pick /edit /'"}}
	if _, err := repo.runWith(t.Context(), options, "rebase", "-i", "HEAD~1"); err != nil {
		t.Fatal(err)
	}
	op := checkOperation(t, repo, OpRebase)
	if !op.Interactive || !op.Stopped || op.Step != 1 || op.Total != 1 || op.Subject != "edit subject" || op.Head != "main" {
		t.Fatalf("interactive rebase edit = %+v", op)
	}
	if err := repo.Continue(t.Context(), "ignored for rebase"); err != nil {
		t.Fatal(err)
	}
	if subject := readLastCommit(t, repo).Subject; subject != "edit subject" {
		t.Errorf("HEAD after rebase edit = %q", subject)
	}
	checkOperation(t, repo, OpNone)
}

func TestOperationSequencer(t *testing.T) {
	for command, kind := range map[string]OperationKind{"cherry-pick": OpCherryPick, "revert": OpRevert} {
		t.Run(command, func(t *testing.T) {
			for _, action := range []string{"continue", "abort", "skip"} {
				t.Run(action, func(t *testing.T) {
					testOperationSequence(t, command, kind, action)
				})
			}
		})
	}
}

func testOperationSequence(t *testing.T, command string, kind OperationKind, action string) {
	t.Helper()
	repo, fixture := newOperationFixture(t)
	failOperationGit(t, repo, command, fixture.first, fixture.second)
	checkPickStop(t, repo, kind, "topic first")
	if err := repo.Continue(t.Context(), ""); !errors.Is(err, ErrUnresolved) {
		t.Fatalf("continue with unresolved %s = %v", command, err)
	}
	resolveOperationTestFile(t, repo, "first.txt")
	assertOperationConflictAgain(t, repo.Continue(t.Context(), "first custom message"))
	if commit := readLastCommit(t, repo); commit.Subject != "first custom message" {
		t.Fatalf("first custom commit = %+v", commit)
	}
	checkPickStop(t, repo, kind, "topic second")
	ctx := t.Context()
	switch action {
	case "continue":
		resolveOperationTestFile(t, repo, "second.txt")
		if err := repo.Continue(ctx, "second custom message"); err != nil {
			t.Fatal(err)
		}
		if commit := readLastCommit(t, repo); commit.Subject != "second custom message" {
			t.Fatalf("second custom commit = %+v", commit)
		}
	case "abort":
		if err := repo.Abort(ctx); err != nil || readLastCommit(t, repo).Hash != fixture.onto {
			t.Fatalf("abort %s = %v", command, err)
		}
	case "skip":
		if err := repo.Skip(ctx); err != nil || readLastCommit(t, repo).Subject != "first custom message" {
			t.Fatalf("skip %s = %v", command, err)
		}
	}
	checkOperation(t, repo, OpNone)
}

func TestOperationContinueAfterManualCommit(t *testing.T) {
	for command, kind := range map[string]OperationKind{"cherry-pick": OpCherryPick, "revert": OpRevert} {
		t.Run(command, func(t *testing.T) {
			repo, fixture := newOperationFixture(t)
			failOperationGit(t, repo, command, fixture.first, fixture.second)
			resolveOperationTestFile(t, repo, "first.txt")
			repoGit(t, repo, "commit", "-m", "manual commit")
			manual := readLastCommit(t, repo).Hash
			checkOperation(t, repo, kind)
			assertOperationConflictAgain(t, repo.Continue(t.Context(), "custom retry message"))
			if head := readLastCommit(t, repo).Hash; head != manual {
				t.Errorf("HEAD after resuming a manual commit = %s, want %s", head, manual)
			}
			checkPickStop(t, repo, kind, "topic second")
			resolveOperationTestFile(t, repo, "second.txt")
			if err := repo.Continue(t.Context(), ""); err != nil {
				t.Fatal(err)
			}
			want := "topic second"
			if kind == OpRevert {
				want = "Revert \"topic second\""
			}
			if head := readLastCommit(t, repo); head.Subject != want {
				t.Errorf("HEAD after continuing %s = %+v, want subject %q", command, head, want)
			}
			checkOperation(t, repo, OpNone)
		})
	}
}

func checkPickStop(t *testing.T, repo *Repo, kind OperationKind, subject string) {
	t.Helper()
	op := checkOperation(t, repo, kind)
	if op.Subject != subject || !strings.Contains(op.Message, subject) {
		t.Fatalf("sequencer stop for %q = %+v", subject, op)
	}
}

func assertOperationConflictAgain(t *testing.T, err error) {
	t.Helper()
	var exit *exec.ExitError
	if !errors.Is(err, ErrUnresolved) || !errors.As(err, &exit) {
		t.Fatalf("operation at next conflict = %v, want ErrUnresolved wrapping Git error", err)
	}
}
