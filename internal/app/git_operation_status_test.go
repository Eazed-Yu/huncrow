package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/locales"
)

func TestGitOperationStatusAndMessage(t *testing.T) {
	for _, tc := range []struct {
		op      gitx.Operation
		title   string
		subject string
	}{
		{gitx.Operation{}, "", ""},
		{gitx.Operation{Kind: gitx.OpMerge, Head: "topic"}, locales.GitOpMerging("topic", "main"), ""},
		{gitx.Operation{Kind: gitx.OpRebase, Head: "topic", Onto: "main", Step: 2, Total: 3, Subject: "fix docs"}, locales.GitOpRebasingStep("topic", "main", 2, 3), "fix docs"},
		{gitx.Operation{Kind: gitx.OpRebase, Stopped: true, Subject: "fix docs"}, locales.GitOpStopped("fix docs"), ""},
		{gitx.Operation{Kind: gitx.OpCherryPick, Subject: "pick"}, locales.GitOpCherryPicking(), "pick"},
		{gitx.Operation{Kind: gitx.OpRevert, Subject: "undo"}, locales.GitOpReverting(), "undo"},
	} {
		title, subject := operationStatus(gitx.Status{Branch: "main", Operation: tc.op})
		if title != tc.title || subject != tc.subject {
			t.Errorf("%v status = (%q, %q), want (%q, %q)", tc.op.Kind, title, subject, tc.title, tc.subject)
		}
	}
	op := gitx.Operation{Kind: gitx.OpMerge, Message: "default\n\n# Conflicts:\n#\tx\n"}
	if got := operationMessage(op, "  "); got != "default" {
		t.Fatalf("default message = %q", got)
	}
	if got := operationMessage(op, "typed"); got != "typed" {
		t.Fatalf("edited message = %q", got)
	}
	op.Kind = gitx.OpRebase
	if got := operationMessage(op, "ignored"); got != "" {
		t.Fatalf("rebase passed a message: %q", got)
	}
	if locales.GitConflictCount(1) == locales.GitConflictCount(2) {
		t.Fatal("conflict count did not change")
	}
}

func TestGitOperationContinuationInRealRepository(t *testing.T) {
	bin, err := gitx.Detect(os.Environ(), "")
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	git := func(args ...string) ([]byte, error) {
		cmd := exec.Command(bin.Path, append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		return cmd.CombinedOutput()
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := git(args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-qb", "main")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")
	run("config", "commit.gpgsign", "false")
	write("base\n")
	run("add", "file.txt")
	run("commit", "-qm", "base")
	run("checkout", "-qb", "topic")
	write("theirs\n")
	run("commit", "-qam", "topic")
	run("checkout", "-q", "main")
	write("ours\n")
	run("commit", "-qam", "main")
	repo, err := bin.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := repo.Merge(ctx, "topic", gitx.MergeOptions{}); !errors.Is(err, gitx.ErrConflicts) {
		t.Fatalf("merge = %v", err)
	}
	op, err := repo.Operation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	message := operationMessage(op, "")
	if err := repo.Continue(ctx, message); classifyOperationOutcome(err) != operationNeedsResolution {
		t.Fatalf("unresolved continue = %v", err)
	}
	if err := repo.ResolveOurs(ctx, "file.txt"); err != nil {
		t.Fatal(err)
	}
	if err := repo.Continue(ctx, message); classifyOperationOutcome(err) != operationFinished {
		t.Fatalf("resolved continue = %v", err)
	}
	got := strings.TrimSpace(run("log", "-1", "--format=%B"))
	if got != "Merge branch 'topic'" {
		t.Fatalf("committed message = %q", got)
	}

	_, exit := git("show", "bad-ref")
	stoppedAgain := errors.Join(gitx.ErrUnresolved, exit)
	if got := classifyOperationOutcome(stoppedAgain); got != operationConflictedAgain {
		t.Fatalf("sequencer stopped outcome = %v", got)
	}
	w := &Workbench{git: newTestGitState()}
	prior := gitx.Operation{Kind: gitx.OpCherryPick, Subject: "same subject", Message: "previous message"}
	w.git.status.Operation = prior
	w.git.status.Operation.Message = "next message\n\n# Conflicts:\n#\tfile.txt\n"
	w.git.opMsg = "edited previous message"
	w.finishGitOperation(prior, "skip", stoppedAgain)
	if w.git.opMsg != "next message" || len(w.toasts) != 1 || w.toasts[0].Title != locales.GitOpConflictedAgain() {
		t.Fatalf("sequencer next stop kept the previous draft or missed the toast: %q, %v", w.git.opMsg, w.toasts)
	}
	if got := classifyOperationOutcome(gitx.ErrNoOperation); got != operationFailed {
		t.Fatalf("failed operation outcome = %v", got)
	}
}

func TestGitConflictDialogSelectionAndCommitGuard(t *testing.T) {
	d := &gitConflictDialog{paths: []string{"a", "b", "c"}}
	d.selection.choose(d.paths, 0, false, false)
	d.selection.choose(d.paths, 2, false, true)
	if got := d.selected(); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("shift selection = %v", got)
	}
	d.selection.choose(d.paths, 1, true, false)
	if got := d.selected(); !slices.Equal(got, []string{"a", "c"}) {
		t.Fatalf("platform-mod selection = %v", got)
	}
	for kind := gitx.BothModified; kind <= gitx.BothDeleted; kind++ {
		f := gitx.FileStatus{Conflict: true, ConflictKind: kind}
		if reason := conflictMergeUnavailable(f); (reason == "") != (kind == gitx.BothModified || kind == gitx.BothAdded) {
			t.Errorf("conflict kind %d merge availability = %q", kind, reason)
		}
	}
	w := &Workbench{git: newTestGitState()}
	w.git.repo, w.git.conflicts = &gitx.Repo{}, 1
	w.commit(commitPlain)
	if w.git.busy || len(w.toasts) != 1 || w.toasts[0].Title != locales.GitCommitConflicted() {
		t.Fatal("commit did not reject unresolved files")
	}
	w.git.conflicts = 0
	w.refreshConflictDialog(d)
	if len(d.paths) != 0 || len(d.selected()) != 0 {
		t.Fatal("resolved files retained a dialog selection")
	}
}

func TestGitRebaseBranchLabels(t *testing.T) {
	branches := []gitx.Branch{
		{Name: "origin/main", Remote: true, Commit: "1234567890aaa"},
		{Name: "z-main", Commit: "1234567890aaa"},
		{Name: "main", Commit: "1234567890aaa"},
		{Name: "different", Commit: "123457000aaaa"},
	}
	tests := []struct {
		onto string
		want string
	}{
		{"1234567", "main"},
		{"1234567890aaa", "main"},
		{"1234570", "different"},
		{"0000000", "0000000"},
	}
	for _, tc := range tests {
		if got := rebaseOntoLabel(tc.onto, branches); got != tc.want {
			t.Errorf("onto %q = %q, want %q", tc.onto, got, tc.want)
		}
	}
	if got := rebaseOntoLabel("1234567", branches[:1]); got != "origin/main" {
		t.Errorf("remote-only target = %q", got)
	}
	st := gitx.Status{Detached: true, Head: "7654321000a", Operation: gitx.Operation{
		Kind: gitx.OpRebase, Head: "feature/work", Onto: "1234567",
	}}
	if got := branchDisplayLabel(st); got != locales.GitRebaseBranch("feature/work") {
		t.Errorf("detached rebase label = %q", got)
	}
	g := newTestGitState(&repoState{status: st, rebaseOnto: "main"})
	title, _ := g.operationStatus()
	if title != locales.GitOpRebasing("feature/work", "main") || g.status.Operation.Onto != "1234567" {
		t.Fatalf("operation title = %q, status target = %q", title, g.status.Operation.Onto)
	}
	st.Operation = gitx.Operation{}
	if got := branchDisplayLabel(st); got != "7654321" {
		t.Errorf("ordinary detached label = %q", got)
	}
}

func TestGitConflictColumnStatuses(t *testing.T) {
	modified, deleted := locales.GitConflictSideModified(), locales.GitConflictSideDeleted()
	added, absent := locales.GitConflictSideAdded(), locales.GitConflictSideAbsent()
	for _, tc := range []struct {
		kind         gitx.ConflictKind
		ours, theirs string
	}{
		{gitx.BothModified, modified, modified},
		{gitx.BothAdded, added, added},
		{gitx.DeletedByUs, deleted, modified},
		{gitx.DeletedByThem, modified, deleted},
		{gitx.AddedByUs, added, absent},
		{gitx.AddedByThem, absent, added},
		{gitx.BothDeleted, deleted, deleted},
	} {
		ours, theirs := conflictSideStatuses(tc.kind)
		if ours != tc.ours || theirs != tc.theirs {
			t.Errorf("%v = (%q, %q), want (%q, %q)", tc.kind, ours, theirs, tc.ours, tc.theirs)
		}
	}
	st := gitx.Status{Branch: "main", Operation: gitx.Operation{Kind: gitx.OpMerge}}
	if ours := conflictOursBranch(st, "HEAD", ""); ours != "main" {
		t.Errorf("merge ours returned %q", ours)
	}
	st.Detached, st.Operation.Kind = true, gitx.OpRebase
	if ours := conflictOursBranch(st, "onto", ""); ours != "onto" {
		t.Errorf("rebase ours returned %q", ours)
	}
	st.Operation.Onto = "457162b"
	if ours := conflictOursBranch(st, "457162b", "main"); ours != "main" {
		t.Errorf("rebase ours with mapped onto returned %q", ours)
	}
}
