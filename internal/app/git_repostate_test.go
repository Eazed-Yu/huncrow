package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/gitx"
)

func newTestGitState(rs ...*repoState) gitState {
	var g gitState
	if len(rs) > 0 && rs[0] != nil {
		g.repoState = rs[0]
	}
	g.init()
	return g
}

func openTempGitRepo(t *testing.T, files map[string]string) (*gitx.Repo, string) {
	t.Helper()
	bin, err := gitx.Detect(os.Environ(), "")
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command(bin.Path, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q")
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	if len(files) > 0 {
		runGit("add", ".")
		runGit("commit", "-q", "-m", "initial")
	}
	repo, err := bin.Open(dir)
	if err != nil {
		t.Fatalf("bin.Open(%s): %v", dir, err)
	}
	return repo, repo.Root()
}

func waitSignal(t *testing.T, ch <-chan struct{}, desc string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", desc)
	}
}

func runNextUpdate(t *testing.T, updates <-chan func(), desc string) {
	t.Helper()
	select {
	case fn := <-updates:
		fn()
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for update: %s", desc)
	}
}

func drainTestUpdates(updates <-chan func()) {
	for {
		select {
		case fn := <-updates:
			fn()
		default:
			return
		}
	}
}

func TestGitRepoStateMultiRepoStatusIsolation(t *testing.T) {
	w := newTestWorkbench(t, "")
	repoA, rootA := openTempGitRepo(t, map[string]string{"a.txt": "alpha\n"})
	repoB, rootB := openTempGitRepo(t, map[string]string{"b.txt": "beta\n"})

	rsA := w.openRepoState(gitx.DiscoveredRepo{Root: rootA, Rel: "repo-a", Initialized: true}, repoA, rootA, rootA, ".", ".")
	rsB := w.openRepoState(gitx.DiscoveredRepo{Root: rootB, Rel: "repo-b", Initialized: true}, repoB, rootB, rootB, ".", ".")
	t.Cleanup(func() { w.closeAllRepos() })

	w.activateRepoState(rsA)

	w.applyStatus(rsA, statusResult{
		seq: 1,
		st: gitx.Status{
			Branch: "main",
			Head:   "aaaa1111",
			Files: []gitx.FileStatus{
				{Path: "a.txt", Index: '.', Worktree: 'M'},
			},
		},
	})

	if w.git.status.Branch != "main" || !w.git.loaded {
		t.Fatalf("active status = (%q, loaded=%v); want (main, true)", w.git.status.Branch, w.git.loaded)
	}
	if _, ok := w.git.marks[rsA.absPath("a.txt")]; !ok {
		t.Fatalf("active repo marks missing a.txt: %+v", w.git.marks)
	}
	wantRowsA := slices.Clone(w.git.rows)
	if !slices.ContainsFunc(wantRowsA, func(r gitRow) bool { return r.file.Path == "a.txt" }) {
		t.Fatalf("active rows missing a.txt: %+v", wantRowsA)
	}

	// Non-current repo status must update rsB only and leave active repo + view untouched.
	w.applyStatus(rsB, statusResult{
		seq: 1,
		st: gitx.Status{
			Branch: "feature-b",
			Head:   "bbbb2222",
			Files: []gitx.FileStatus{
				{Path: "b.txt", Index: '?', Worktree: '?'},
			},
		},
	})

	if rsB.status.Branch != "feature-b" || !rsB.loaded {
		t.Fatalf("rsB status = (%q, loaded=%v); want (feature-b, true)", rsB.status.Branch, rsB.loaded)
	}
	if _, ok := rsB.marks[rsB.absPath("b.txt")]; !ok {
		t.Fatalf("rsB marks missing b.txt: %+v", rsB.marks)
	}
	if _, ok := rsB.byRel["b.txt"]; !ok {
		t.Fatalf("rsB byRel missing b.txt: %+v", rsB.byRel)
	}

	if w.git.status.Branch != "main" || w.git.status.Head != "aaaa1111" {
		t.Fatalf("non-current status polluted active status: %+v", w.git.status)
	}
	if _, leaked := w.git.marks[rsB.absPath("b.txt")]; leaked {
		t.Fatalf("non-current mark leaked into active marks: %+v", w.git.marks)
	}
	if !slices.Equal(w.git.rows, wantRowsA) {
		t.Fatalf("non-current status changed active rows = %+v; want %+v", w.git.rows, wantRowsA)
	}

	// Subsequent active repo status updates the view normally without affecting rsB.
	w.applyStatus(rsA, statusResult{
		seq: 2,
		st: gitx.Status{
			Branch: "main",
			Head:   "aaaa2222",
			Files: []gitx.FileStatus{
				{Path: "a.txt", Index: 'M', Worktree: '.'},
				{Path: "a2.txt", Index: '?', Worktree: '?'},
			},
		},
	})

	if w.git.status.Head != "aaaa2222" || w.git.staged != 1 || len(w.git.untrackedFiles) != 1 {
		t.Fatalf("active repo status not updated: head=%q staged=%d untracked=%d", w.git.status.Head, w.git.staged, len(w.git.untrackedFiles))
	}
	if !slices.ContainsFunc(w.git.rows, func(r gitRow) bool { return r.file.Path == "a2.txt" }) {
		t.Fatalf("active view rows missing a2.txt: %+v", w.git.rows)
	}
	if rsB.status.Branch != "feature-b" || len(rsB.untrackedFiles) != 1 || rsB.untrackedFiles[0].Path != "b.txt" {
		t.Fatalf("active update altered rsB: status=%+v untracked=%+v", rsB.status, rsB.untrackedFiles)
	}
}

func TestGitRepoStateCloseDiscardsLateCallbacks(t *testing.T) {
	w := newTestWorkbench(t, "")
	updates := make(chan func(), 64)
	w.updateFn = func(fn func()) {
		updates <- fn
	}

	repoA, rootA := openTempGitRepo(t, map[string]string{"a.txt": "alpha\n"})
	repoB, rootB := openTempGitRepo(t, map[string]string{"b.txt": "beta\n"})

	rsA := w.openRepoState(gitx.DiscoveredRepo{Root: rootA, Rel: "repo-a", Initialized: true}, repoA, rootA, rootA, ".", ".")
	rsB := w.openRepoState(gitx.DiscoveredRepo{Root: rootB, Rel: "repo-b", Initialized: true}, repoB, rootB, rootB, ".", ".")
	t.Cleanup(func() { w.closeAllRepos() })

	w.activateRepoState(rsA)

	// Seed baseline state on rsB (draining its stash read) so we can verify closing rsA leaves rsB untouched.
	w.applyStatus(rsB, statusResult{
		seq: 1,
		st: gitx.Status{
			Branch: "keep-b",
			Head:   "bbbb1111",
			Files:  []gitx.FileStatus{{Path: "b.txt", Index: '.', Worktree: 'M'}},
		},
	})
	runNextUpdate(t, updates, "baseline rsB stash read")
	wantSubB := []gitx.Submodule{{Path: "libs/b", Status: gitx.SubmoduleCurrent}}
	w.applySubmodulesFor(rsB, rsB.gen, rsB.submodulesGen, wantSubB, nil)

	// Open a repoBound form for rsA; closing rsA must clear it.
	formA := &formDialog{id: "form-a", open: true}
	w.showGitForm(formA)
	if w.form != formA || formA.repo != rsA {
		t.Fatalf("showGitForm did not bind formA to rsA: form=%v repo=%v", w.form, formA.repo)
	}

	genA, subGenA := rsA.gen, rsA.submodulesGen
	writeStarted := make(chan struct{})
	releaseWrite := make(chan struct{})
	writeDoneCalled := false

	ok := w.startGitMutationFor(rsA, "test-mutation", false, func(_ context.Context, _ *gitx.Repo) error {
		close(writeStarted)
		<-releaseWrite
		return nil
	}, func(error) {
		writeDoneCalled = true
	})
	if !ok {
		t.Fatal("startGitMutationFor(rsA) returned false; want true")
	}
	waitSignal(t, writeStarted, "mutation goroutine start")

	// Queue late status and submodule callbacks captured before close.
	statusCallbackRan := false
	w.updateRepo(rsA, genA, func() {
		statusCallbackRan = true
		w.applyStatus(rsA, statusResult{
			seq: 50,
			st:  gitx.Status{Branch: "late-a", Files: []gitx.FileStatus{{Path: "late.txt", Index: '?', Worktree: '?'}}},
		})
	})
	w.updateRepo(rsA, genA, func() {
		w.applySubmodulesFor(rsA, genA, subGenA, []gitx.Submodule{{Path: "libs/late"}}, nil)
	})

	// Close rsA while its write is still in flight.
	w.closeRepoState(rsA)
	if !rsA.closed || rsA.repo != nil {
		t.Fatalf("after closeRepoState: closed=%v repo=%v; want true, nil", rsA.closed, rsA.repo)
	}
	if w.form != nil {
		t.Fatal("closeRepoState did not close form bound to rsA")
	}
	if _, exists := w.git.repos[repoStateKey(rootA)]; exists {
		t.Fatal("closeRepoState left rsA in w.git.repos")
	}
	if got := w.git.repos[repoStateKey(rootB)]; got != rsB {
		t.Fatalf("closeRepoState(rsA) affected rsB registration: got %v, want %v", got, rsB)
	}

	// Closing another repo must NOT dismiss a form bound to rsB.
	w.activateRepoState(rsB)
	formB := &formDialog{id: "form-b", open: true}
	w.showGitForm(formB)
	repoC, rootC := openTempGitRepo(t, map[string]string{"c.txt": "gamma\n"})
	rsC := w.openRepoState(gitx.DiscoveredRepo{Root: rootC, Rel: "repo-c", Initialized: true}, repoC, rootC, rootC, ".", ".")
	w.closeRepoState(rsC)
	if w.form != formB {
		t.Fatal("closeRepoState(rsC) unexpectedly dismissed form bound to rsB")
	}

	// Release the in-flight mutation and execute all 3 queued callbacks (status, submodule, write).
	close(releaseWrite)
	runNextUpdate(t, updates, "late status callback for rsA")
	runNextUpdate(t, updates, "late submodule callback for rsA")
	runNextUpdate(t, updates, "late mutation callback for rsA")

	// Also exercise direct late delivery of status & submodules for the closed repo.
	w.applyStatus(rsA, statusResult{
		seq: 99,
		st:  gitx.Status{Branch: "direct-late", Files: []gitx.FileStatus{{Path: "ghost.txt", Index: '?', Worktree: '?'}}},
	})
	w.applySubmodulesFor(rsA, genA, subGenA, []gitx.Submodule{{Path: "libs/ghost"}}, nil)

	if statusCallbackRan || writeDoneCalled {
		t.Fatalf("late callbacks executed for closed rsA: status=%v writeDone=%v", statusCallbackRan, writeDoneCalled)
	}
	if rsA.loaded || len(rsA.status.Files) != 0 || rsA.submodulesLoaded || len(rsA.submodules) != 0 {
		t.Fatalf("closed rsA mutated by late results: loaded=%v files=%+v subLoaded=%v subs=%+v",
			rsA.loaded, rsA.status.Files, rsA.submodulesLoaded, rsA.submodules)
	}
	if rsB.closed || rsB.status.Branch != "keep-b" || len(rsB.byRel) != 1 || !slices.Equal(rsB.submodules, wantSubB) {
		t.Fatalf("rsB disturbed by closing rsA: closed=%v branch=%q byRel=%+v subs=%+v",
			rsB.closed, rsB.status.Branch, rsB.byRel, rsB.submodules)
	}
}

func TestGitRepoStateDistinctGenerationsAndReopen(t *testing.T) {
	w := newTestWorkbench(t, "")
	updates := make(chan func(), 32)
	w.updateFn = func(fn func()) {
		updates <- fn
	}

	repoA1, rootA := openTempGitRepo(t, map[string]string{"a.txt": "alpha\n"})
	repoB, rootB := openTempGitRepo(t, map[string]string{"b.txt": "beta\n"})

	rsA1 := w.openRepoState(gitx.DiscoveredRepo{Root: rootA, Rel: "repo-a", Initialized: true}, repoA1, rootA, rootA, ".", ".")
	rsB := w.openRepoState(gitx.DiscoveredRepo{Root: rootB, Rel: "repo-b", Initialized: true}, repoB, rootB, rootB, ".", ".")
	t.Cleanup(func() { w.closeAllRepos() })

	if rsA1.gen == 0 || rsB.gen == 0 || rsA1.gen == rsB.gen {
		t.Fatalf("generations must be non-zero and distinct: rsA1.gen=%d rsB.gen=%d", rsA1.gen, rsB.gen)
	}

	w.activateRepoState(rsA1)
	oldGen := rsA1.gen

	staleRepoRan := false
	staleCurrentRan := false
	w.updateRepo(rsA1, oldGen, func() {
		staleRepoRan = true
		rsA1.readErr = "stale"
	})
	w.updateCurrentRepo(rsA1, oldGen, func() {
		staleCurrentRan = true
	})

	// Close and reopen the same repository root.
	w.closeRepoState(rsA1)
	bin, err := gitx.Detect(os.Environ(), "")
	if err != nil {
		t.Skip(err)
	}
	repoA2, err := bin.Open(rootA)
	if err != nil {
		t.Fatalf("reopen %s: %v", rootA, err)
	}
	rsA2 := w.openRepoState(gitx.DiscoveredRepo{Root: rootA, Rel: "repo-a", Initialized: true}, repoA2, rootA, rootA, ".", ".")
	w.activateRepoState(rsA2)

	if rsA2 == rsA1 || rsA2.gen == oldGen || rsA2.gen == rsB.gen {
		t.Fatalf("reopened repo must have a fresh state and unique gen: old=%d new=%d other=%d", oldGen, rsA2.gen, rsB.gen)
	}
	if w.git.repos[repoStateKey(rootA)] != rsA2 {
		t.Fatalf("repos map does not point to reopened rsA2")
	}

	// Drain queued callbacks from the old lifetime: none may run or touch rsA2.
	drainTestUpdates(updates)
	if staleRepoRan || staleCurrentRan || rsA2.readErr != "" {
		t.Fatalf("old callbacks ran after reopen: staleRepo=%v staleCurrent=%v newErr=%q", staleRepoRan, staleCurrentRan, rsA2.readErr)
	}
	if w.git.repoValid(rsA1, oldGen) || w.git.repoIsCurrent(rsA1, oldGen) {
		t.Fatal("old (rsA1, oldGen) still considered valid after reopen")
	}

	// Callbacks for the reopened repoState and generation are accepted.
	freshRepoRan := false
	freshCurrentRan := false
	w.updateRepo(rsA2, rsA2.gen, func() { freshRepoRan = true })
	w.updateCurrentRepo(rsA2, rsA2.gen, func() { freshCurrentRan = true })
	drainTestUpdates(updates)
	if !freshRepoRan || !freshCurrentRan {
		t.Fatalf("reopened callbacks did not run: repo=%v current=%v", freshRepoRan, freshCurrentRan)
	}
}

func TestGitRepoStateWriteBlockedIsolation(t *testing.T) {
	w := newTestWorkbench(t, "")
	updates := make(chan func(), 32)
	w.updateFn = func(fn func()) {
		updates <- fn
	}

	repoA, rootA := openTempGitRepo(t, map[string]string{"a.txt": "alpha\n"})
	repoB, rootB := openTempGitRepo(t, map[string]string{"b.txt": "beta\n"})

	rsA := w.openRepoState(gitx.DiscoveredRepo{Root: rootA, Rel: "repo-a", Initialized: true}, repoA, rootA, rootA, ".", ".")
	rsB := w.openRepoState(gitx.DiscoveredRepo{Root: rootB, Rel: "repo-b", Initialized: true}, repoB, rootB, rootB, ".", ".")
	t.Cleanup(func() { w.closeAllRepos() })

	w.activateRepoState(rsA)

	if rsA.writeBlocked() || rsB.writeBlocked() {
		t.Fatalf("idle repos should not be writeBlocked: rsA=%v rsB=%v", rsA.writeBlocked(), rsB.writeBlocked())
	}

	rsA.busy = true
	if !rsA.writeBlocked() || !w.git.writeBlocked() {
		t.Fatal("busy rsA should report writeBlocked() == true")
	}
	if rsB.writeBlocked() {
		t.Fatal("busy rsA caused rsB.writeBlocked() == true; want false")
	}

	// Even while rsA is busy, rsB can start and complete its own mutation independently.
	bDoneCalled := false
	if !w.startGitMutationFor(rsB, "noop-b", false, func(_ context.Context, _ *gitx.Repo) error {
		return nil
	}, func(err error) {
		if err != nil {
			t.Errorf("rsB mutation err = %v; want nil", err)
		}
		bDoneCalled = true
	}) {
		t.Fatal("startGitMutationFor(rsB) blocked while only rsA is busy")
	}
	if !rsB.busy {
		t.Fatal("expected rsB.busy == true while its mutation runs")
	}
	runNextUpdate(t, updates, "rsB mutation completion")
	if !bDoneCalled || rsB.busy {
		t.Fatalf("rsB mutation completion: done=%v busy=%v; want true, false", bDoneCalled, rsB.busy)
	}
	// Drain the stash read scheduled by applyStatus(rsB, ...) cleanly.
	runNextUpdate(t, updates, "rsB post-mutation stash read")
	if !rsA.busy {
		t.Fatal("rsB mutation completion unexpectedly cleared rsA.busy")
	}

	rsA.busy = false
	rsA.remote = &remoteOp{kind: remoteFetch}
	if !rsA.writeBlocked() || rsB.writeBlocked() {
		t.Fatalf("remote on rsA: rsA=%v rsB=%v; want true, false", rsA.writeBlocked(), rsB.writeBlocked())
	}

	rsA.remote = nil
	rsA.pending["a.txt"] = true
	if !rsA.writeBlocked() || rsB.writeBlocked() {
		t.Fatalf("pending on rsA: rsA=%v rsB=%v; want true, false", rsA.writeBlocked(), rsB.writeBlocked())
	}
}

func TestGitRepoStatePlaceholderSafe(t *testing.T) {
	w := New(Options{})
	t.Cleanup(w.shutdown)

	checkPlaceholder := func(label string) {
		t.Helper()
		if w.git.repoState == nil {
			t.Fatalf("%s: embedded repoState is nil", label)
		}
		if w.git.repo != nil {
			t.Fatalf("%s: w.git.repo = %v; want nil", label, w.git.repo)
		}
		if !w.git.closed {
			t.Fatalf("%s: placeholder closed = false; want true", label)
		}
		_ = w.git.status
		_ = w.git.marks
		_ = w.git.dirs
		_ = w.git.byRel
		_ = w.git.submodules
		_ = w.git.loaded
		if w.git.writeBlocked() {
			t.Fatalf("%s: placeholder writeBlocked() = true; want false", label)
		}
		if w.git.integrationBlocked() {
			t.Fatalf("%s: placeholder integrationBlocked() = true; want false", label)
		}
		if w.git.allStaged() {
			t.Fatalf("%s: placeholder allStaged() = true; want false", label)
		}
		if title, subject := w.git.operationStatus(); title != "" || subject != "" {
			t.Fatalf("%s: placeholder operationStatus = (%q, %q); want empty", label, title, subject)
		}
		if disabled, reason := w.git.submoduleActionDisabled(); disabled || reason != "" {
			t.Fatalf("%s: placeholder submoduleActionDisabled = (%v, %q); want (false, \"\")", label, disabled, reason)
		}
		if _, ok := w.git.relPath("/tmp/any.txt"); ok {
			t.Fatalf("%s: placeholder relPath returned ok=true", label)
		}
		if w.git.changesAffectRepo(nil) {
			t.Fatalf("%s: placeholder changesAffectRepo(nil) = true", label)
		}
		if open := w.git.openRepoStates(); len(open) != 0 {
			t.Fatalf("%s: openRepoStates() = %d; want 0", label, len(open))
		}
	}

	checkPlaceholder("after New")

	repo, root := openTempGitRepo(t, map[string]string{"a.txt": "alpha\n"})
	rs := w.openRepoState(gitx.DiscoveredRepo{Root: root, Rel: ".", Initialized: true}, repo, root, root, ".", ".")
	w.activateRepoState(rs)
	if w.git.repo == nil || w.git.closed {
		t.Fatalf("active repo expected open: repo=%v closed=%v", w.git.repo, w.git.closed)
	}

	w.closeRepo()
	checkPlaceholder("after closeRepo")
}
