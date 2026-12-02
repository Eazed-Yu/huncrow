package gitx

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseOperationConflictKinds(t *testing.T) {
	for code, kind := range map[string]ConflictKind{
		"UU": BothModified, "AA": BothAdded, "DU": DeletedByUs, "UD": DeletedByThem,
		"AU": AddedByUs, "UA": AddedByThem, "DD": BothDeleted,
	} {
		record := "u " + code + " N... 100644 100644 100644 100644 a b c path\x00"
		status, err := parseStatus([]byte(record))
		if err != nil || len(status.Files) != 1 {
			t.Fatalf("parsing %s: %+v, %v", code, status, err)
		}
		file := status.Files[0]
		if !file.Conflict || file.ConflictKind != kind || file.Index != code[0] || file.Worktree != code[1] {
			t.Errorf("status %s = %+v, want conflict kind %v", code, file, kind)
		}
	}
	if _, err := parseFileStatus("u ZZ N... 100644 100644 100644 100644 a b c path"); err == nil {
		t.Error("invalid unmerged status code accepted")
	}
}

func TestOperationNone(t *testing.T) {
	repo := newTestRepo(t)
	if op := checkOperation(t, repo, OpNone); op != (Operation{}) {
		t.Fatalf("no operation = %+v", op)
	}
	checkNoOperationActions(t, repo)
}

func checkNoOperationActions(t *testing.T, repo *Repo) {
	t.Helper()
	ctx := t.Context()
	for _, err := range []error{repo.Continue(ctx, ""), repo.Abort(ctx), repo.Skip(ctx)} {
		if !errors.Is(err, ErrNoOperation) {
			t.Errorf("action without operation = %v, want ErrNoOperation", err)
		}
	}
}

func TestOperationMerge(t *testing.T) {
	for _, action := range []string{"default", "custom", "abort"} {
		t.Run(action, func(t *testing.T) {
			repo, fixture := newOperationFixture(t)
			ctx := t.Context()
			failOperationGit(t, repo, "merge", "topic")
			op := checkOperation(t, repo, OpMerge)
			if op.Head != "topic" || op.Onto != shortOperationTestRef(t, repo, fixture.second) ||
				!strings.HasPrefix(op.Message, "Merge branch 'topic'") {
				t.Fatalf("merge operation = %+v", op)
			}
			if err := repo.Continue(ctx, "unresolved"); !errors.Is(err, ErrUnresolved) {
				t.Fatalf("unresolved merge continue = %v", err)
			}
			if err := repo.Skip(ctx); err == nil {
				t.Fatal("merge skip succeeded")
			}
			if action == "abort" {
				if err := repo.Abort(ctx); err != nil || readLastCommit(t, repo).Hash != fixture.onto {
					t.Fatalf("merge abort = %v", err)
				}
			} else {
				checkMergeContinue(t, repo, action)
			}
			checkOperation(t, repo, OpNone)
		})
	}
}

func checkMergeContinue(t *testing.T, repo *Repo, action string) {
	t.Helper()
	resolveOperationTestFile(t, repo, "first.txt")
	resolveOperationTestFile(t, repo, "second.txt")
	msg := ""
	if action == "custom" {
		msg = "custom 'merge' message\n\nBody."
	}
	if err := repo.Continue(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	commitMsg := strings.TrimSpace(string(repoGit(t, repo, "log", "-1", "--format=%B")))
	if msg != "" && commitMsg != msg || msg == "" && !strings.HasPrefix(commitMsg, "Merge branch 'topic'") {
		t.Errorf("merge commit message = %q", commitMsg)
	}
	if parents := strings.Fields(string(repoGit(t, repo, "log", "-1", "--format=%P"))); len(parents) != 2 {
		t.Errorf("merge commit parents = %v", parents)
	}
}

func TestOperationLinkedWorktree(t *testing.T) {
	repo, _ := newOperationFixture(t)
	linked := filepath.Join(t.TempDir(), "linked")
	repoGit(t, repo, "worktree", "add", "-b", "linked", linked, "main")
	id, err := InspectWorkspace(linked)
	if err != nil {
		t.Fatal(err)
	}
	worktree, err := repo.git.OpenTrusted(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	failOperationGit(t, worktree, "merge", "topic")
	checkOperation(t, worktree, OpMerge)
	checkOperation(t, repo, OpNone)
	if err := worktree.Abort(t.Context()); err != nil {
		t.Fatal(err)
	}
	checkOperation(t, worktree, OpNone)
	if err := os.Rename(linked, linked+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(linked, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := worktree.Operation(t.Context()); !errors.Is(err, ErrWorkspaceChanged) {
		t.Fatalf("operation read from replaced trusted worktree: %v", err)
	}
	if err := worktree.Abort(t.Context()); !errors.Is(err, ErrWorkspaceChanged) {
		t.Fatalf("abort in replaced trusted worktree: %v", err)
	}
}

func TestOperationStatusWithoutDetails(t *testing.T) {
	repo, _ := newOperationFixture(t)
	failOperationGit(t, repo, "merge", "topic")
	message := filepath.Join(repo.GitDir(), "MERGE_MSG")
	if err := os.Remove(message); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(message, 0o700); err != nil {
		t.Fatal(err)
	}
	want := Operation{Kind: OpMerge}
	if op, err := repo.Operation(t.Context()); err == nil || op != want {
		t.Fatalf("unreadable operation details = %+v, %v", op, err)
	}
	status := readGitStatus(t, repo)
	if !status.Merging || status.Operation != want || len(status.Files) != 2 || !status.Files[0].Conflict {
		t.Fatalf("status with unreadable details = %+v", status)
	}
}

func TestOperationGitAM(t *testing.T) {
	repo, fixture := newOperationFixture(t)
	patch := repoGit(t, repo, "format-patch", "-1", "--stdout", fixture.first)
	if _, err := repo.runWith(t.Context(), commandOptions{stdin: bytes.NewReader(patch)}, "am", "-3"); err == nil {
		t.Fatal("expected patch conflict")
	}
	if op, err := repo.Operation(t.Context()); op.Kind != OpNone || err != nil {
		t.Fatalf("operation when git am is active = %+v, %v", op, err)
	}
	if status := readGitStatus(t, repo); !status.Rebasing || status.Operation.Kind != OpNone {
		t.Fatalf("legacy status with git am = %+v", status)
	}
	checkNoOperationActions(t, repo)
	repoGit(t, repo, "am", "--abort")
}

type operationFixture struct{ onto, first, second string }

func newOperationFixture(t *testing.T) (*Repo, operationFixture) {
	t.Helper()
	repo := newTestRepo(t)
	repoGit(t, repo, "config", "core.abbrev", "11")
	repoGit(t, repo, "config", "core.editor", "false")
	putGitFile(t, repo, "first.txt", "common first\n")
	putGitFile(t, repo, "second.txt", "common second\n")
	commitOperationTestFiles(t, repo, "base", "first.txt", "second.txt")
	repoGit(t, repo, "checkout", "-b", "topic")
	putGitFile(t, repo, "first.txt", "topic first\n")
	first := commitOperationTestFiles(t, repo, "topic first", "first.txt")
	putGitFile(t, repo, "second.txt", "topic second\n")
	second := commitOperationTestFiles(t, repo, "topic second", "second.txt")
	repoGit(t, repo, "checkout", "main")
	putGitFile(t, repo, "first.txt", "main first\n")
	putGitFile(t, repo, "second.txt", "main second\n")
	onto := commitOperationTestFiles(t, repo, "main changes", "first.txt", "second.txt")
	return repo, operationFixture{onto: onto, first: first, second: second}
}

func commitOperationTestFiles(t *testing.T, repo *Repo, subject string, files ...string) string {
	t.Helper()
	repoGit(t, repo, append([]string{"add", "--"}, files...)...)
	repoGit(t, repo, "commit", "-m", subject)
	return readLastCommit(t, repo).Hash
}

func checkOperation(t *testing.T, repo *Repo, kind OperationKind) Operation {
	t.Helper()
	op, err := repo.Operation(t.Context())
	if err != nil || op.Kind != kind {
		t.Fatalf("operation = %+v, %v, want kind %v", op, err, kind)
	}
	status := readGitStatus(t, repo)
	if status.Operation != op || status.Merging != (kind == OpMerge) || status.Rebasing != (kind == OpRebase) {
		t.Fatalf("status = %+v, want operation %+v", status, op)
	}
	return op
}

func shortOperationTestRef(t *testing.T, repo *Repo, ref string) string {
	t.Helper()
	return strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "--short", ref)))
}

func failOperationGit(t *testing.T, repo *Repo, args ...string) {
	t.Helper()
	if _, err := repo.run(t.Context(), args...); err == nil {
		t.Fatalf("git %v succeeded, want it to stop for conflicts", args)
	}
}

func resolveOperationTestFile(t *testing.T, repo *Repo, file string) {
	t.Helper()
	putGitFile(t, repo, file, "resolved "+file+"\n")
	if err := repo.Stage(t.Context(), file); err != nil {
		t.Fatal(err)
	}
}
