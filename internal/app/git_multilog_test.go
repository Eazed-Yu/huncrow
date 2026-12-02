package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/locales"
)

func runGitAt(t *testing.T, gitBin, dir string, extraEnv []string, args ...string) string {
	t.Helper()
	cmd := exec.Command(gitBin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=MultiLog Test",
		"GIT_AUTHOR_EMAIL=multilog@example.test",
		"GIT_COMMITTER_NAME=MultiLog Test",
		"GIT_COMMITTER_EMAIL=multilog@example.test",
	)
	cmd.Env = append(cmd.Env, extraEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestGitMultiLogMergeOrderPaginationAndCompositeKeys(t *testing.T) {
	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	mkCommit := func(hash string, mins int) gitx.LogCommit {
		return gitx.LogCommit{
			Hash:    hash,
			Short:   gitLogShort(hash),
			Subject: "commit-" + hash,
			Author:  "Alice",
			When:    t0.Add(time.Duration(mins) * time.Minute),
		}
	}

	rsA := &repoState{real: "/ws/repo-a", target: gitx.DiscoveredRepo{Root: "/ws/repo-a", Rel: "repo-a"}}
	rsB := &repoState{real: "/ws/repo-b", target: gitx.DiscoveredRepo{Root: "/ws/repo-b", Rel: "repo-b"}}
	keyA, keyB := gitLogRepoKey(rsA), gitLogRepoKey(rsB)

	t.Run("merge by time and repo order tie-break", func(t *testing.T) {
		var s gitLogState
		s.applyMultiPage([]gitLogMultiPageResult{
			{
				rs: rsA, repoKey: keyA, name: "repo-a", order: 0, colorIdx: 0, fetched: true,
				res: gitx.LogResult{
					Commits: []gitx.LogCommit{mkCommit("a3", 30), mkCommit("a1", 10)},
					HasMore: false,
				},
			},
			{
				rs: rsB, repoKey: keyB, name: "repo-b", order: 1, colorIdx: 1, fetched: true,
				res: gitx.LogResult{
					Commits: []gitx.LogCommit{mkCommit("b2", 20), mkCommit("b1", 10)},
					HasMore: false,
				},
			},
		}, true, true)

		if !s.multi || len(s.graph) != 0 || s.more {
			t.Fatalf("unexpected multi state: multi=%v graph=%d more=%v", s.multi, len(s.graph), s.more)
		}
		got := make([]string, len(s.entries))
		for i, e := range s.entries {
			got[i] = e.repoName + ":" + e.commit.Hash
		}
		want := []string{"repo-a:a3", "repo-b:b2", "repo-a:a1", "repo-b:b1"}
		if !slices.Equal(got, want) {
			t.Fatalf("merged order = %v; want %v", got, want)
		}
	})

	t.Run("next page keeps already displayed rows stable", func(t *testing.T) {
		var s gitLogState
		// Page 1: repo-a has [30, 20] (more), repo-b has [25, 5] (more).
		// Watermark stops once repo-a empties so [a30, b25, a20] are shown while b5 waits in buffer.
		s.applyMultiPage([]gitLogMultiPageResult{
			{
				rs: rsA, repoKey: keyA, name: "repo-a", order: 0, colorIdx: 0, fetched: true,
				res: gitx.LogResult{
					Commits: []gitx.LogCommit{mkCommit("a30", 30), mkCommit("a20", 20)},
					HasMore: true,
				},
			},
			{
				rs: rsB, repoKey: keyB, name: "repo-b", order: 1, colorIdx: 1, fetched: true,
				res: gitx.LogResult{
					Commits: []gitx.LogCommit{mkCommit("b25", 25), mkCommit("b05", 5)},
					HasMore: true,
				},
			},
		}, true, true)

		page1 := make([]string, len(s.entries))
		for i, e := range s.entries {
			page1[i] = e.key()
		}
		if len(page1) != 3 || !s.more {
			t.Fatalf("page1 entries=%v more=%v; want 3 entries and more=true", page1, s.more)
		}

		// Page 2: repo-a yields [a15, a01] (including a skewed commit a28 newer than a20),
		// repo-b yields [b03]. Previously shown rows must remain an unchanged prefix.
		s.applyMultiPage([]gitLogMultiPageResult{
			{
				rs: rsA, repoKey: keyA, name: "repo-a", order: 0, colorIdx: 0, fetched: true,
				res: gitx.LogResult{
					Commits: []gitx.LogCommit{mkCommit("a28", 28), mkCommit("a15", 15), mkCommit("a01", 1)},
					HasMore: false,
				},
			},
			{
				rs: rsB, repoKey: keyB, name: "repo-b", order: 1, colorIdx: 1, fetched: true,
				res: gitx.LogResult{
					Commits: []gitx.LogCommit{mkCommit("b03", 3)},
					HasMore: false,
				},
			},
		}, false, false)

		if s.more {
			t.Fatal("expected more=false after all streams finished")
		}
		got := make([]string, len(s.entries))
		for i, e := range s.entries {
			got[i] = e.key()
		}
		if !slices.Equal(got[:len(page1)], page1) {
			t.Fatalf("already displayed rows jumped: prefix=%v, want %v", got[:len(page1)], page1)
		}
		gotHashes := gitCommitHashes(s.commits, false)
		wantHashes := []string{"a30", "b25", "a20", "a28", "a15", "b05", "b03", "a01"}
		if !slices.Equal(gotHashes, wantHashes) {
			t.Fatalf("all hashes after page 2 = %v; want %v", gotHashes, wantHashes)
		}
	})

	t.Run("identical commit hash across two repos uses non-colliding composite keys", func(t *testing.T) {
		var s gitLogState
		same := mkCommit("deadbeef1234", 50)
		s.applyMultiPage([]gitLogMultiPageResult{
			{
				rs: rsA, repoKey: keyA, name: "repo-a", order: 0, colorIdx: 0, fetched: true,
				res: gitx.LogResult{Commits: []gitx.LogCommit{same}},
			},
			{
				rs: rsB, repoKey: keyB, name: "repo-b", order: 1, colorIdx: 1, fetched: true,
				res: gitx.LogResult{Commits: []gitx.LogCommit{same}},
			},
		}, true, true)

		if len(s.entries) != 2 {
			t.Fatalf("entries = %d; want 2 distinct rows for identical hash across repos", len(s.entries))
		}
		kA, kB := s.entries[0].key(), s.entries[1].key()
		if kA == kB {
			t.Fatalf("composite keys collided: %q == %q", kA, kB)
		}

		s.selected.Add(kA)
		if !s.selected.Has(kA) || s.selected.Has(kB) {
			t.Fatalf("selection collided between repos: hasA=%v hasB=%v", s.selected.Has(kA), s.selected.Has(kB))
		}
		sel := s.selectedEntries(nil)
		if len(sel) != 1 || sel[0].repo != rsA {
			t.Fatalf("selectedEntries = %+v; want only rsA", sel)
		}
		if common, ok := commonEntryRepo(sel, nil); !ok || common != rsA {
			t.Fatalf("commonEntryRepo(single) = (%v, %v); want (rsA, true)", common, ok)
		}

		// Selecting both repos' entries reports mixed repos.
		s.selected.Add(kB)
		if common, ok := commonEntryRepo(s.selectedEntries(nil), nil); ok || common != nil {
			t.Fatalf("commonEntryRepo(mixed) = (%v, %v); want (nil, false)", common, ok)
		}

		// Pinning a commit with the same hash from rsB does not collide with rsA's row.
		pin := gitLogEntry{repo: rsB, repoKey: keyB, commit: mkCommit("pinhash", 60)}
		s.pinnedEntry = &pin
		rows := s.tableEntries(nil)
		if len(rows) != 3 || rows[0].key() != pin.key() {
			t.Fatalf("pinned entry in tableEntries = %+v; want pin at index 0", rows)
		}
	})

	t.Run("partial repo error still renders healthy repo commits", func(t *testing.T) {
		var s gitLogState
		s.applyMultiPage([]gitLogMultiPageResult{
			{
				rs: rsA, repoKey: keyA, name: "repo-a", order: 0, fetched: true,
				res: gitx.LogResult{Commits: []gitx.LogCommit{mkCommit("ok1", 20)}, HasMore: true},
			},
			{
				rs: rsB, repoKey: keyB, name: "repo-b", order: 1, fetched: true,
				err: errors.New("corrupt object"),
			},
		}, true, true)
		if len(s.entries) != 1 || s.entries[0].commit.Hash != "ok1" || !s.more {
			t.Fatalf("partial failure lost healthy repo: entries=%+v more=%v", s.entries, s.more)
		}
	})

	t.Run("metadata union merges branches tags and authors", func(t *testing.T) {
		merged := mergeGitLogMetadata([]gitLogMetadata{
			{
				email:    "alice@example.test",
				branches: []gitx.Branch{{Name: "main", Current: true}, {Name: "feat-a"}},
				tags:     []gitx.Tag{{Name: "v1.0"}},
				remotes:  []gitx.Remote{{Name: "origin"}},
				authors:  []gitx.Author{{Name: "Alice", Email: "alice@example.test", Commits: 3}},
			},
			{
				email:    "bob@example.test",
				branches: []gitx.Branch{{Name: "main"}, {Name: "feat-b", Current: true}},
				tags:     []gitx.Tag{{Name: "v1.0"}, {Name: "v2.0"}},
				remotes:  []gitx.Remote{{Name: "origin"}, {Name: "upstream"}},
				authors: []gitx.Author{
					{Name: "Alice", Email: "alice@example.test", Commits: 2},
					{Name: "Bob", Email: "bob@example.test", Commits: 10},
				},
			},
		})
		if len(merged.branches) != 3 || len(merged.tags) != 2 || len(merged.remotes) != 2 {
			t.Fatalf("merged counts: branches=%d tags=%d remotes=%d", len(merged.branches), len(merged.tags), len(merged.remotes))
		}
		if len(merged.authors) != 2 || merged.authors[0].Name != "Bob" || merged.authors[1].Name != "Alice" || merged.authors[1].Commits != 5 {
			t.Fatalf("merged authors = %+v; want Bob(10), Alice(5)", merged.authors)
		}
	})
}

func TestGitMultiLogDefaultSelectionToggleAndClose(t *testing.T) {
	w := newTestWorkbench(t, "")
	ws := t.TempDir()
	if realWS, err := filepath.EvalSymlinks(ws); err == nil {
		ws = realWS
	}
	repoA, rootA, _ := initTempGitAt(t, filepath.Join(ws, "repo-a"), map[string]string{"a.txt": "alpha\n"})
	repoB, rootB, _ := initTempGitAt(t, filepath.Join(ws, "repo-b"), map[string]string{"b.txt": "beta\n"})
	t.Cleanup(func() { w.closeAllRepos() })

	targetA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootA, Rel: "repo-a", Initialized: true}
	targetB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootB, Rel: "repo-b", Initialized: true}
	rsA := w.openRepoState(targetA, repoA, ws, rootA, ".", "repo-a")
	rsB := w.openRepoState(targetB, repoB, ws, rootB, ".", "repo-b")
	w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{targetA, targetB}}
	w.git.invalidateRepoForCache()
	w.activateRepoState(rsA)

	// 1. Default selection with active editor tab belonging to rsB.
	tabB := &docTab{id: 1, kind: kindText, path: filepath.Join(rootB, "b.txt")}
	tabSettings := &docTab{id: 2, kind: kindSettings}
	w.tabs = []*docTab{tabB, tabSettings}
	w.activate(tabB.id, false)

	w.showGitLog()
	if got := w.gitLogRepos(); len(got) != 1 || got[0] != rsB {
		t.Fatalf("default log repos with editor in rsB = %v; want [rsB]", got)
	}

	// 2. Default selection without an editor file falls back to Git panel's active repo (rsA).
	w.activate(tabSettings.id, false)
	w.git.log = gitLogState{}
	w.showGitLog()
	if got := w.gitLogRepos(); len(got) != 1 || got[0] != rsA {
		t.Fatalf("default log repos without editor file = %v; want [rsA]", got)
	}

	// 3. Cannot unselect the last remaining repository.
	if w.toggleGitLogRepo(rsA) {
		t.Fatal("toggleGitLogRepo allowed unselecting the last repository")
	}
	if got := w.gitLogRepos(); len(got) != 1 || got[0] != rsA {
		t.Fatalf("repos after blocked unselect = %v; want [rsA]", got)
	}

	// 4. Add second repo -> merged mode; bindGitLogRepo narrows back to single repo.
	if !w.toggleGitLogRepo(rsB) {
		t.Fatal("toggleGitLogRepo(rsB) returned false; want true")
	}
	if got := w.gitLogRepos(); len(got) != 2 || !w.git.log.multi {
		t.Fatalf("repos after adding rsB = %d multi=%v; want 2, true", len(got), w.git.log.multi)
	}

	w.bindGitLogRepo(rsB)
	if got := w.gitLogRepos(); len(got) != 1 || got[0] != rsB || w.git.log.multi {
		t.Fatalf("after bindGitLogRepo(rsB): repos=%v multi=%v; want [rsB], false", got, w.git.log.multi)
	}

	// 5. Re-enable both repos, then close rsB -> removed from filter and log invalidated.
	w.toggleGitLogRepo(rsA)
	if len(w.gitLogRepos()) != 2 {
		t.Fatalf("expected 2 selected repos before close, got %d", len(w.gitLogRepos()))
	}
	genBefore := w.git.log.generation
	w.bottomOpen = false
	w.closeRepoState(rsB)
	if got := w.gitLogRepos(); len(got) != 1 || got[0] != rsA || w.git.log.multi {
		t.Fatalf("after closeRepoState(rsB): repos=%v multi=%v; want [rsA], false", got, w.git.log.multi)
	}
	if !w.git.log.dirty || w.git.log.generation == genBefore {
		t.Fatalf("closeRepoState(rsB) did not invalidate log: dirty=%v genBefore=%d genAfter=%d",
			w.git.log.dirty, genBefore, w.git.log.generation)
	}
}

func TestGitMultiLogStaleGenerationAndSingleRepoGraph(t *testing.T) {
	bin, err := gitx.Detect(os.Environ(), "")
	if err != nil {
		t.Skip(err)
	}
	w := newTestWorkbench(t, "")
	updates := make(chan func(), 64)
	w.updateFn = func(fn func()) { updates <- fn }
	t.Cleanup(func() { w.closeAllRepos() })

	ws := t.TempDir()
	if realWS, err := filepath.EvalSymlinks(ws); err == nil {
		ws = realWS
	}
	repoA, rootA, _ := initTempGitAt(t, filepath.Join(ws, "repo-a"), map[string]string{"a.txt": "1\n"})
	repoB, rootB, _ := initTempGitAt(t, filepath.Join(ws, "repo-b"), map[string]string{"b.txt": "1\n"})

	// Create a branch that exists only in repoA to verify per-repo ref filtering.
	runGitAt(t, bin.Path, rootA, nil, "switch", "-qc", "only-a")
	if err := os.WriteFile(filepath.Join(rootA, "a.txt"), []byte("2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitAt(t, bin.Path, rootA, nil, "add", "a.txt")
	runGitAt(t, bin.Path, rootA, nil, "commit", "-qm", "alpha-only-branch")

	targetA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootA, Rel: "repo-a", Initialized: true}
	targetB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootB, Rel: "repo-b", Initialized: true}
	rsA := w.openRepoState(targetA, repoA, ws, rootA, ".", "repo-a")
	rsB := w.openRepoState(targetB, repoB, ws, rootB, ".", "repo-b")
	w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{targetA, targetB}}
	w.git.invalidateRepoForCache()
	w.activateRepoState(rsA)

	// Single repo: still builds branch graph.
	w.bindGitLogRepo(rsA)
	w.loadGitLog(true, true)
	runNextUpdate(t, updates, "single repo log load")
	if w.git.log.multi || len(w.git.log.commits) < 2 || len(w.git.log.graph) != len(w.git.log.commits) {
		t.Fatalf("single-repo log did not build graph: multi=%v commits=%d graph=%d",
			w.git.log.multi, len(w.git.log.commits), len(w.git.log.graph))
	}
	// Drain the async loadGitLogPushed spawned by the single-repo load before starting multi-repo loads.
	runNextUpdate(t, updates, "single repo pushed")
	drainTestUpdates(updates)

	// Multi repo: stale generation result must be discarded when filter changes.
	w.toggleGitLogRepo(rsB)
	w.git.log.state.Text = "alpha-only-branch"
	w.loadGitLog(true, true)
	oldUpdate := <-updates

	// Change filter before old update applies -> bumps generation.
	w.git.log.state.Text = ""
	w.git.log.state.Refs = []string{"refs/heads/only-a"}
	w.gitLogFilterChanged()
	w.loadGitLog(true, true)
	newUpdate := <-updates

	// Apply old result first: must be ignored.
	oldUpdate()
	if len(w.git.log.entries) != 0 {
		t.Fatalf("stale generation page was applied: entries=%+v", w.git.log.entries)
	}

	// Apply fresh result: repoA filtered to only-a, repoB ignored unmatched ref and still returned commits.
	newUpdate()
	if !w.git.log.multi || len(w.git.log.graph) != 0 || w.git.log.err != "" {
		t.Fatalf("fresh multi-repo load failed: multi=%v graph=%d err=%q", w.git.log.multi, len(w.git.log.graph), w.git.log.err)
	}
	hasA, hasB := false, false
	for _, e := range w.git.log.entries {
		if e.repo == rsA {
			hasA = true
		}
		if e.repo == rsB {
			hasB = true
		}
	}
	if !hasA || !hasB {
		t.Fatalf("expected commits from both rsA and rsB (unmatched ref ignored on rsB), got hasA=%v hasB=%v entries=%+v",
			hasA, hasB, w.git.log.entries)
	}
}

func TestGitMultiLogDialogsRepoSelectionAndSwitch(t *testing.T) {
	bin, err := gitx.Detect(os.Environ(), "")
	if err != nil {
		t.Skip(err)
	}
	w := newTestWorkbench(t, "")
	updates := make(chan func(), 64)
	w.updateFn = func(fn func()) { updates <- fn }
	t.Cleanup(func() { w.closeAllRepos() })

	ws := t.TempDir()
	if realWS, err := filepath.EvalSymlinks(ws); err == nil {
		ws = realWS
	}
	repoA, rootA, _ := initTempGitAt(t, filepath.Join(ws, "repo-a"), map[string]string{"a.txt": "alpha\n"})
	repoB, rootB, _ := initTempGitAt(t, filepath.Join(ws, "repo-b"), map[string]string{"b.txt": "beta\n"})
	runGitAt(t, bin.Path, rootA, nil, "branch", "branch-a")
	runGitAt(t, bin.Path, rootA, nil, "tag", "v-taken")
	runGitAt(t, bin.Path, rootB, nil, "branch", "branch-b")

	targetA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootA, Rel: "repo-a", Initialized: true}
	targetB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootB, Rel: "repo-b", Initialized: true}
	rsA := w.openRepoState(targetA, repoA, ws, rootA, ".", "repo-a")
	rsB := w.openRepoState(targetB, repoB, ws, rootB, ".", "repo-b")
	rsA.loaded, rsB.loaded = true, true
	rsA.status.Files = []gitx.FileStatus{{Path: "a.txt", Index: '.', Worktree: 'M'}}
	rsB.status.Files = []gitx.FileStatus{{Path: "b.txt", Index: '.', Worktree: 'M'}}
	w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{targetA, targetB}}
	w.git.invalidateRepoForCache()
	w.activateRepoState(rsA)

	// 1. Default repo follows active editor file (rsB), falls back to Git panel repo (rsA).
	tabB := &docTab{id: 1, kind: kindText, path: filepath.Join(rootB, "b.txt")}
	tabSettings := &docTab{id: 2, kind: kindSettings}
	w.tabs = []*docTab{tabB, tabSettings}
	w.activate(tabB.id, false)

	w.openStashForm(nil)
	if w.form == nil || w.form.repo != rsB || !w.form.repoSelectable {
		t.Fatalf("openStashForm with editor in rsB: form=%+v", w.form)
	}
	w.form = nil

	w.activate(tabSettings.id, false)
	w.openStashForm(nil)
	if w.form == nil || w.form.repo != rsA || !w.form.repoSelectable {
		t.Fatalf("openStashForm without editor file: form=%+v", w.form)
	}
	// Context-specific stash has fixed repo and no dropdown.
	w.openStashFormFor(rsB, []string{"b.txt"})
	if w.form == nil || w.form.repo != rsB || w.form.repoSelectable {
		t.Fatalf("openStashFormFor should not show repo picker: form=%+v", w.form)
	}
	w.form = nil

	// Context-specific tag form (from commit rev) has no dropdown; general openTagForm("") does.
	w.openTagFormFor(rsB, "HEAD")
	if w.form == nil || w.form.repo != rsB || w.form.repoSelectable {
		t.Fatalf("openTagFormFor(rev) should not show repo picker: form=%+v", w.form)
	}
	w.openTagForm("")
	if w.form == nil || w.form.repo != rsA || !w.form.repoSelectable {
		t.Fatalf("openTagForm(\"\") should default to rsA and be repo-selectable: form=%+v", w.form)
	}
	w.form = nil

	// 2. Switching repo in merge form updates bound rs, repoBound availability, and discards late read from old repo.
	drainTestUpdates(updates)
	w.openMergeForm()
	d := w.form
	if d == nil || d.repo != rsA || !d.repoSelectable {
		t.Fatalf("openMergeForm initial state = %+v; want repo=rsA", d)
	}
	// Capture the read from rsA before running it.
	oldRepoRead := <-updates

	// Switch dialog to rsB.
	if !w.switchGitFormRepo(d, rsB) {
		t.Fatal("switchGitFormRepo(rsB) returned false")
	}
	if d.repo != rsB || d.repoGen != rsB.gen {
		t.Fatalf("after switch: repo=%v gen=%d; want rsB gen=%d", d.repo, d.repoGen, rsB.gen)
	}

	// repoBound availability now tracks rsB, not rsA.
	rsA.busy = true
	if !d.available() {
		t.Fatal("rsA.busy blocked form after switching to rsB")
	}
	rsA.busy = false
	rsB.busy = true
	if d.available() {
		t.Fatal("rsB.busy did not block form bound to rsB")
	}
	rsB.busy = false

	// Run stale callback from rsA: must be discarded (d.disabled remains true).
	oldRepoRead()
	if !d.disabled {
		t.Fatal("late gitFormRead from old repo rsA was applied after switching to rsB")
	}

	// Run fresh callback from rsB: must apply and enable the dialog.
	newRepoRead := <-updates
	newRepoRead()
	if d.disabled || d.err != "" {
		t.Fatalf("fresh gitFormRead from rsB did not apply: disabled=%v err=%q", d.disabled, d.err)
	}

	// Closing the old repo rsA keeps the form open; closing the newly bound rsB dismisses it.
	w.closeRepoState(rsA)
	if w.form != d {
		t.Fatal("closing old repo rsA unexpectedly dismissed form switched to rsB")
	}
	w.closeRepoState(rsB)
	if w.form != nil {
		t.Fatal("closing bound repo rsB did not dismiss form")
	}
}

func TestGitMultiLogSubmoduleCompare(t *testing.T) {
	bin, err := gitx.Detect(os.Environ(), "")
	if err != nil {
		t.Skip(err)
	}
	base := t.TempDir()
	upstreamDir := filepath.Join(base, "sub-upstream")
	parentDir := filepath.Join(base, "parent")
	if err := os.MkdirAll(upstreamDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Initialize upstream submodule repo with initial commit c1.
	runGitAt(t, bin.Path, upstreamDir, nil, "init", "-qb", "main")
	if err := os.WriteFile(filepath.Join(upstreamDir, "lib.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitAt(t, bin.Path, upstreamDir, nil, "add", "lib.txt")
	runGitAt(t, bin.Path, upstreamDir, nil, "commit", "-qm", "sub c1")
	c1 := runGitAt(t, bin.Path, upstreamDir, nil, "rev-parse", "HEAD")

	// Initialize parent repo and add submodule at libs/sub (records c1).
	runGitAt(t, bin.Path, parentDir, nil, "init", "-qb", "main")
	runGitAt(t, bin.Path, parentDir, nil, "-c", "protocol.file.allow=always", "submodule", "add", "-q", upstreamDir, "libs/sub")
	runGitAt(t, bin.Path, parentDir, nil, "commit", "-qm", "add submodule")

	// Commit an unfetched commit in upstreamDir (never fetched into libs/sub).
	if err := os.WriteFile(filepath.Join(upstreamDir, "unfetched.txt"), []byte("remote only\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitAt(t, bin.Path, upstreamDir, nil, "add", "unfetched.txt")
	runGitAt(t, bin.Path, upstreamDir, nil, "commit", "-qm", "unfetched commit")
	unfetchedHash := runGitAt(t, bin.Path, upstreamDir, nil, "rev-parse", "HEAD")

	// Advance submodule checkout by 2 local commits (c2, c3).
	subDir := filepath.Join(parentDir, "libs", "sub")
	if err := os.WriteFile(filepath.Join(subDir, "lib.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitAt(t, bin.Path, subDir, nil, "add", "lib.txt")
	runGitAt(t, bin.Path, subDir, nil, "commit", "-qm", "sub c2")
	c2 := runGitAt(t, bin.Path, subDir, nil, "rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(subDir, "lib.txt"), []byte("v3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitAt(t, bin.Path, subDir, nil, "add", "lib.txt")
	runGitAt(t, bin.Path, subDir, nil, "commit", "-qm", "sub c3")
	c3 := runGitAt(t, bin.Path, subDir, nil, "rev-parse", "HEAD")

	parentRepo, err := bin.Open(parentDir)
	if err != nil {
		t.Fatalf("open parent: %v", err)
	}
	subRepo, err := bin.Open(subDir)
	if err != nil {
		t.Fatalf("open submodule: %v", err)
	}
	ctx := t.Context()

	// Verify parent's Submodules() reports recorded=c1 and checked=c3.
	subs, err := parentRepo.Submodules(ctx)
	if err != nil || len(subs) != 1 || subs[0].Recorded != c1 || subs[0].Checked != c3 {
		t.Fatalf("parent.Submodules() = %+v, %v; want recorded=%s checked=%s", subs, err, c1, c3)
	}

	// 1. Submodule advanced 2 commits -> added=2, missing=0.
	ahead := readSubmoduleComparison(ctx, subRepo, c1, c3, submoduleCompareLimit)
	if ahead.status != submoduleCompareOK || ahead.err != nil {
		t.Fatalf("ahead comparison failed: %+v", ahead)
	}
	if len(ahead.added) != 2 || len(ahead.missing) != 0 || ahead.addedMore || ahead.missingMore {
		t.Fatalf("ahead counts = added:%d(more=%v) missing:%d(more=%v); want 2, 0",
			len(ahead.added), ahead.addedMore, len(ahead.missing), ahead.missingMore)
	}
	if got := gitCommitHashes(ahead.added, false); !slices.Equal(got, []string{c3, c2}) {
		t.Fatalf("ahead commits = %v; want [%s, %s]", got, c3, c2)
	}

	// 2. Limit truncation sets addedMore when commits exceed limit.
	capped := readSubmoduleComparison(ctx, subRepo, c1, c3, 1)
	if capped.status != submoduleCompareOK || len(capped.added) != 1 || !capped.addedMore {
		t.Fatalf("capped comparison = len:%d more:%v; want 1, true", len(capped.added), capped.addedMore)
	}

	// 3. Rewinding to earlier commit swaps the two counts: added=0, missing=2.
	behind := readSubmoduleComparison(ctx, subRepo, c3, c1, submoduleCompareLimit)
	if behind.status != submoduleCompareOK || behind.err != nil {
		t.Fatalf("behind comparison failed: %+v", behind)
	}
	if len(behind.added) != 0 || len(behind.missing) != 2 {
		t.Fatalf("behind counts = added:%d missing:%d; want 0, 2", len(behind.added), len(behind.missing))
	}

	// 4. Recorded commit missing in submodule returns recognizable RecordedMissing status.
	missingRecorded := readSubmoduleComparison(ctx, subRepo, unfetchedHash, c3, submoduleCompareLimit)
	if missingRecorded.status != submoduleCompareRecordedMissing || missingRecorded.err != nil {
		t.Fatalf("missing recorded status = %v err=%v; want submoduleCompareRecordedMissing, nil",
			missingRecorded.status, missingRecorded.err)
	}

	// 5. Context menu availability, disabled tooltip reasons, and click-to-log binding.
	w := newTestWorkbench(t, "")
	updates := make(chan func(), 64)
	w.updateFn = func(fn func()) { updates <- fn }
	t.Cleanup(func() { w.closeAllRepos() })

	parentDisc := gitx.DiscoveredRepo{Kind: gitx.RepoEnclosing, Root: parentRepo.Root(), Rel: ".", Initialized: true}
	subDisc := gitx.DiscoveredRepo{Kind: gitx.RepoSubmodule, Root: subRepo.Root(), Rel: "libs/sub", Parent: parentRepo.Root(), Initialized: true}
	parentRS := w.openRepoState(parentDisc, parentRepo, parentRepo.Root(), parentRepo.Root(), ".", ".")
	parentRS.submodules = subs
	w.activateRepoState(parentRS)
	w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{parentDisc, subDisc}}
	w.git.invalidateRepoForCache()

	subFile := gitx.FileStatus{Path: "libs/sub", Submodule: true, SubmoduleState: gitx.SubmoduleState{CommitChanged: true}}

	// Submodule not open yet, requiring consent -> disabled with consent tooltip.
	w.git.discovery.Repos[1].NeedsConsent = true
	if entry, ok := w.submoduleCompareMenuEntry(parentRS, subFile); !ok || !entry.Disabled || entry.Tooltip != locales.GitSubmoduleCompareNeedsConsent() {
		t.Fatalf("needs-consent entry = %+v, ok=%v", entry, ok)
	}

	// Ignored submodule -> disabled with ignored tooltip.
	w.git.discovery.Repos[1].NeedsConsent = false
	w.git.ignoredRepos = []string{"libs/sub"}
	if entry, ok := w.submoduleCompareMenuEntry(parentRS, subFile); !ok || !entry.Disabled || entry.Tooltip != locales.GitSubmoduleCompareIgnored() {
		t.Fatalf("ignored entry = %+v, ok=%v", entry, ok)
	}
	w.git.ignoredRepos = nil

	// CommitChanged=false -> menu entry omitted.
	unchangedFile := gitx.FileStatus{Path: "libs/sub", Submodule: true}
	if _, ok := w.submoduleCompareMenuEntry(parentRS, unchangedFile); ok {
		t.Fatal("compare menu item should not appear when CommitChanged is false")
	}

	// Submodule open -> enabled menu entry; clicking commit c2 binds log to only subRS,
	// selects c2 immediately, and lands on c2 after the log finishes loading.
	subRS := w.openRepoState(subDisc, subRepo, parentRepo.Root(), subRepo.Root(), ".", "libs/sub")
	if entry, ok := w.submoduleCompareMenuEntry(parentRS, subFile); !ok || entry.Disabled || entry.Do == nil {
		t.Fatalf("open submodule entry = %+v, ok=%v; want enabled", entry, ok)
	}
	w.openSubmoduleCommitInLog(subRS, ahead.added[1])
	if !w.bottomOpen || w.section != sectionGitLog {
		t.Fatalf("openSubmoduleCommitInLog did not open Git Log: bottomOpen=%v section=%v", w.bottomOpen, w.section)
	}
	if got := w.gitLogRepos(); len(got) != 1 || got[0] != subRS || w.git.log.multi {
		t.Fatalf("openSubmoduleCommitInLog filter = %v multi=%v; want [subRS], false", got, w.git.log.multi)
	}
	if !w.git.log.selected.Has(c2) {
		t.Fatalf("openSubmoduleCommitInLog did not select commit %s", c2)
	}
	waitUpdateUntil(t, updates, func() bool {
		return w.git.log.loaded && len(w.git.log.commits) >= 3 && w.git.log.pendingJumpEntry == nil
	}, "submodule log load after jump")
	if !w.git.log.selected.Has(c2) || w.git.log.pinned != nil || w.git.log.scrollHash != c2 {
		t.Fatalf("after submodule log load: selected=%v pinned=%v scrollHash=%q; want %s unpinned",
			w.git.log.selected.Has(c2), w.git.log.pinned, w.git.log.scrollHash, c2)
	}
}
