package gitx

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestInteractiveRebasePlanAndActions(t *testing.T) {
	repo := discardTestRepo(t, "base")
	base := readLastCommit(t, repo).Hash
	hashes := addRewriteCommits(t, repo, "a", "b", "c", "d", "e", "f", "g")
	ctx := rewriteTestContext(t)
	plan, err := repo.RebasePlan(ctx, base[:10])
	if err != nil || !reflect.DeepEqual(plan, pickSteps(hashes)) {
		t.Fatalf("RebasePlan = %#v, %v", plan, err)
	}
	repoGit(t, repo, "config", "core.editor", "false")
	repoGit(t, repo, "config", "sequence.editor", "false")
	repoGit(t, repo, "config", "commit.cleanup", "strip")
	repoGit(t, repo, "config", "rebase.autoSquash", "true")
	repoGit(t, repo, "config", "rebase.abbreviateCommands", "true")
	repoGit(t, repo, "config", "rebase.missingCommitsCheck", "error")
	repoGit(t, repo, "config", "rebase.updateRefs", "true")
	repoGit(t, repo, "branch", "untouched", hashes[0])

	const reword = "# new title\n\nreword body  \n"
	const squash = "combined title\n\n' \" $ `shell` $(shell)\n"
	steps := []RebaseStep{plan[1], plan[0], plan[2], plan[3], plan[4], plan[5], plan[6]}
	steps[1].Action, steps[1].Message = RebaseReword, reword
	steps[3].Action = RebaseSquash
	steps[4].Action = RebaseDrop
	steps[5].Action, steps[5].Message = RebaseSquash, squash
	steps[6].Action = RebaseFixup
	if err := repo.InteractiveRebase(ctx, base, steps); err != nil {
		t.Fatal(err)
	}
	got := string(repoGit(t, repo, "log", "--reverse", "-z", "--format=format:%B", base+"..HEAD"))
	if want := strings.Join([]string{"b\n", reword, squash}, "\x00"); got != want {
		t.Fatalf("rebase messages = %q, want %q", got, want)
	}
	for _, file := range []string{"a", "b", "c", "d", "f", "g"} {
		wantWorktree(t, repo, file, file)
	}
	if strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "untouched"))) != hashes[0] {
		t.Fatal("rebase modified another branch")
	}
	assertRewriteFileMissing(t, repo, "e")
	assertRebaseFilesClean(t, repo)
}

func TestInteractiveRebaseLinkedEdit(t *testing.T) {
	main := discardTestRepo(t, "base")
	base := readLastCommit(t, main).Hash
	dir := filepath.Join(t.TempDir(), "linked ' with space")
	repoGit(t, main, "worktree", "add", "-b", "linked", dir)
	identity, err := InspectWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := rewriteTestContext(t)
	repo, err := main.git.OpenTrusted(ctx, identity)
	if err != nil {
		t.Fatal(err)
	}
	hashes := addRewriteCommits(t, repo, "edit", "reword")
	steps := []RebaseStep{
		{Action: RebaseEdit, Hash: hashes[0]},
		{Action: RebaseReword, Hash: hashes[1], Message: "replacement\n\nbody\n"},
	}
	if err := repo.InteractiveRebase(ctx, base, steps); !errors.Is(err, ErrRebaseStopped) {
		t.Fatalf("edit stop = %v", err)
	}
	op := checkOperation(t, repo, OpRebase)
	if !op.Stopped || !op.Interactive || op.Subject != "edit" {
		t.Fatalf("edit state = %+v", op)
	}
	if _, err := os.Stat(filepath.Join(repo.GitDir(), rebaseMessagesPath, "reword-1")); err != nil {
		t.Fatal(err)
	}
	if err := repo.Continue(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if got := rewriteSubjects(t, repo); got != "root\nedit\nreplacement" {
		t.Fatalf("linked rebase subjects = %q", got)
	}
	if got := readLastCommit(t, main).Hash; got != base {
		t.Fatalf("main worktree HEAD = %q, want %q", got, base)
	}
	assertRebaseFilesClean(t, repo)
	assertRebaseFilesClean(t, main)
}

func TestInteractiveRebaseConflict(t *testing.T) {
	for _, action := range []string{"continue", "skip", "abort"} {
		t.Run(action, func(t *testing.T) {
			repo, fixture := newOperationFixture(t)
			repoGit(t, repo, "switch", "topic")
			ctx := rewriteTestContext(t)
			steps := []RebaseStep{
				{Action: RebaseReword, Hash: fixture.first, Message: "resolved subject\n\nbody\n"},
				{Action: RebaseDrop, Hash: fixture.second},
			}
			if err := repo.InteractiveRebase(ctx, "main", steps); !errors.Is(err, ErrConflicts) {
				t.Fatalf("rebase conflict = %v", err)
			}
			op := checkOperation(t, repo, OpRebase)
			if op.Stopped || !op.Interactive || op.Subject != "topic first" {
				t.Fatalf("conflict state = %+v", op)
			}
			switch action {
			case "continue":
				resolveOperationTestFile(t, repo, "first.txt")
				if err := repo.Continue(ctx, ""); err != nil {
					t.Fatal(err)
				}
				if got := string(repoGit(t, repo, "log", "-1", "--format=format:%B")); got != steps[0].Message {
					t.Fatalf("resolved message = %q", got)
				}
			case "skip":
				if err := repo.Skip(ctx); err != nil || readLastCommit(t, repo).Hash != fixture.onto {
					t.Fatalf("skip = %v, HEAD should point to onto", err)
				}
			case "abort":
				if err := repo.Abort(ctx); err != nil || readLastCommit(t, repo).Hash != fixture.second {
					t.Fatalf("abort = %v, HEAD should point to original tip", err)
				}
			}
			assertRebaseFilesClean(t, repo)
		})
	}
}

func TestInteractiveRebaseInvalidAndDropAll(t *testing.T) {
	repo := discardTestRepo(t, "base")
	base := readLastCommit(t, repo).Hash
	hashes := addRewriteCommits(t, repo, "a", "b")
	ctx := rewriteTestContext(t)
	for _, steps := range [][]RebaseStep{
		nil,
		{{Action: RebasePick, Hash: hashes[0]}, {Action: RebasePick, Hash: "--help"}},
		{{Action: RebasePick, Hash: hashes[0]}, {Action: RebasePick, Hash: hashes[0][:10]}},
		{{Action: RebasePick, Hash: hashes[0]}, {Action: RebasePick, Hash: base}},
		{{Action: RebaseSquash, Hash: hashes[0]}, {Action: RebasePick, Hash: hashes[1]}},
		{{Action: RebasePick, Hash: hashes[0]}, {Action: RebaseReword, Hash: hashes[1], Message: "bad\x00"}},
	} {
		if err := repo.InteractiveRebase(ctx, base, steps); err == nil {
			t.Fatalf("invalid steps succeeded: %#v", steps)
		}
	}
	if got := readLastCommit(t, repo).Hash; got != hashes[1] {
		t.Fatalf("invalid plan changed HEAD = %q", got)
	}
	steps := []RebaseStep{{Action: RebaseDrop, Hash: hashes[0]}, {Action: RebaseDrop, Hash: hashes[1]}}
	if err := repo.InteractiveRebase(ctx, base, steps); err != nil || readLastCommit(t, repo).Hash != base {
		t.Fatalf("drop all range = %v, HEAD should point to base", err)
	}
	if err := repo.InteractiveRebase(ctx, "HEAD", nil); err != nil {
		t.Fatalf("empty range = %v", err)
	}
	assertRebaseFilesClean(t, repo)
}

func TestRebasePlanMergeRange(t *testing.T) {
	repo := discardTestRepo(t, "base")
	base := readLastCommit(t, repo).Hash
	repoGit(t, repo, "switch", "-c", "topic")
	addRewriteCommits(t, repo, "topic")
	repoGit(t, repo, "switch", "main")
	addRewriteCommits(t, repo, "main")
	repoGit(t, repo, "merge", "--no-ff", "--no-edit", "topic")
	ctx := rewriteTestContext(t)
	if _, err := repo.RebasePlan(ctx, base); !errors.Is(err, ErrMergesInRange) {
		t.Fatalf("plan with merge = %v", err)
	}
	if err := repo.InteractiveRebase(ctx, base, nil); !errors.Is(err, ErrMergesInRange) {
		t.Fatalf("rebase with merge = %v", err)
	}
}

func addRewriteCommits(t *testing.T, repo *Repo, names ...string) []string {
	t.Helper()
	hashes := make([]string, 0, len(names))
	for _, name := range names {
		hashes = append(hashes, rewriteCommitFile(t, repo, name, name, name))
	}
	return hashes
}

func pickSteps(hashes []string) []RebaseStep {
	steps := make([]RebaseStep, 0, len(hashes))
	for _, hash := range hashes {
		steps = append(steps, RebaseStep{Action: RebasePick, Hash: hash})
	}
	return steps
}

func assertRebaseFilesClean(t *testing.T, repo *Repo) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(repo.GitDir(), rebaseMessagesPath)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("rebase message directory after end = %v", err)
	}
	files, err := filepath.Glob(filepath.Join(repo.GitDir(), "huncrow-rebase-*"))
	if err != nil || len(files) != 0 {
		t.Fatalf("private sequence editor files after end = %v, %v", files, err)
	}
	checkOperation(t, repo, OpNone)
}

func rewriteTestContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	return ctx
}
