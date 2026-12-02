package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitmulti"
	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/workspace"
	"github.com/Licoy/huncrow/locales"
)

func openCommitReadyGitRepo(t *testing.T, files map[string]string) (*gitx.Repo, string, gitx.Git) {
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
			"GIT_AUTHOR_NAME=Multi Test",
			"GIT_AUTHOR_EMAIL=multi@example.test",
			"GIT_COMMITTER_NAME=Multi Test",
			"GIT_COMMITTER_EMAIL=multi@example.test",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q", "--template=")
	runGit("config", "user.name", "Multi Test")
	runGit("config", "user.email", "multi@example.test")
	runGit("config", "commit.gpgsign", "false")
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
	return repo, repo.Root(), bin
}

func makeDiscoveredIdentity(root string, inode uint64) gitx.WorkspaceIdentity {
	return gitx.WorkspaceIdentity{
		Workspace: gitx.DirectoryIdentity{Path: root, File: [2]uint64{1, inode}},
		Worktree:  gitx.DirectoryIdentity{Path: root, File: [2]uint64{1, inode}},
		GitDir:    gitx.DirectoryIdentity{Path: filepath.Join(root, ".git"), File: [2]uint64{2, inode}},
	}
}

func TestGitMultiRepoDiscoverySync(t *testing.T) {
	ws := filepath.FromSlash("/ws")
	enclosing := gitx.DiscoveredRepo{
		Kind: gitx.RepoEnclosing, Root: ws, Rel: ".", Initialized: true,
		Identity: makeDiscoveredIdentity(ws, 1),
	}
	nestedA := gitx.DiscoveredRepo{
		Kind: gitx.RepoNested, Root: filepath.Join(ws, "apps", "a"), Rel: "apps/a",
		Parent: ws, Initialized: true, Identity: makeDiscoveredIdentity(filepath.Join(ws, "apps", "a"), 2),
	}
	nestedB := gitx.DiscoveredRepo{
		Kind: gitx.RepoNested, Root: filepath.Join(ws, "apps", "b"), Rel: "apps/b",
		Parent: ws, Initialized: true, Identity: makeDiscoveredIdentity(filepath.Join(ws, "apps", "b"), 3),
	}
	nestedC := gitx.DiscoveredRepo{
		Kind: gitx.RepoNested, Root: filepath.Join(ws, "apps", "c"), Rel: "apps/c",
		Parent: ws, Initialized: true, Identity: makeDiscoveredIdentity(filepath.Join(ws, "apps", "c"), 4),
	}
	subInit := gitx.DiscoveredRepo{
		Kind: gitx.RepoSubmodule, Root: filepath.Join(ws, "libs", "ui"), Rel: "libs/ui",
		Parent: ws, Name: "ui", Initialized: true,
		Identity: makeDiscoveredIdentity(filepath.Join(ws, "libs", "ui"), 5),
	}
	subUninit := gitx.DiscoveredRepo{
		Kind: gitx.RepoSubmodule, Root: filepath.Join(ws, "libs", "raw"), Rel: "libs/raw",
		Parent: ws, Name: "raw", Initialized: false,
	}
	consent := gitx.DiscoveredRepo{
		Kind: gitx.RepoNested, Root: filepath.Join(ws, "ext"), Rel: "ext",
		Parent: ws, Initialized: true, NeedsConsent: true,
		Identity: makeDiscoveredIdentity(filepath.Join(ws, "ext"), 6),
	}

	t.Run("initial discovery skips uninitialized and needs-consent repos", func(t *testing.T) {
		disc := []gitx.DiscoveredRepo{enclosing, nestedA, subInit, subUninit, consent}
		plan := planDiscoverySync(disc, nil, nil, gitx.DiscoveredRepo{}, false, false, "", nil)
		if plan.keepActive || !plan.hasNextActive || plan.nextActive.Rel != "." {
			t.Fatalf("active plan = (keep=%v, hasNext=%v, next=%q); want enclosing '.'", plan.keepActive, plan.hasNextActive, plan.nextActive.Rel)
		}
		var openRels []string
		for _, r := range plan.toOpen {
			openRels = append(openRels, r.Rel)
		}
		wantOpen := []string{"apps/a", "libs/ui"}
		if !slices.Equal(openRels, wantOpen) {
			t.Fatalf("toOpen = %v; want %v", openRels, wantOpen)
		}
		if len(plan.toClose) != 0 {
			t.Fatalf("toClose = %d; want 0", len(plan.toClose))
		}
	})

	t.Run("rediscovery closes disappeared, opens newly appeared, keeps active and consented repos", func(t *testing.T) {
		rsEnclosing := &repoState{target: enclosing, real: enclosing.Root, repo: &gitx.Repo{}}
		rsA := &repoState{target: nestedA, real: nestedA.Root, repo: &gitx.Repo{}}
		rsB := &repoState{target: nestedB, real: nestedB.Root, repo: &gitx.Repo{}}
		rsConsent := &repoState{target: consent, real: consent.Root, repo: &gitx.Repo{}}

		open := []*repoState{rsEnclosing, rsA, rsB, rsConsent}
		consented := map[string]gitx.WorkspaceIdentity{repoStateKey(consent.Root): consent.Identity}
		// nestedB disappears, nestedC appears, enclosing/nestedA/consent stay.
		nextDisc := []gitx.DiscoveredRepo{enclosing, nestedA, nestedC, subUninit, consent}
		plan := planDiscoverySync(nextDisc, open, rsEnclosing, enclosing, true, true, "", consented)

		if !plan.keepActive || plan.matchedActive.Rel != "." {
			t.Fatalf("expected active repo '.' to stay unchanged: keep=%v matched=%+v", plan.keepActive, plan.matchedActive)
		}
		if len(plan.toClose) != 1 || plan.toClose[0] != rsB {
			t.Fatalf("toClose = %+v; want [rsB]", plan.toClose)
		}
		if len(plan.toOpen) != 1 || plan.toOpen[0].Rel != "apps/c" {
			t.Fatalf("toOpen = %+v; want [apps/c]", plan.toOpen)
		}
	})

	t.Run("switching open repos preserves merged selection, collapse, and other repo diff tabs", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		repoA, rootA, _ := openCommitReadyGitRepo(t, map[string]string{"a.txt": "alpha\n"})
		repoB, rootB, _ := openCommitReadyGitRepo(t, map[string]string{"b.txt": "beta\n"})
		t.Cleanup(func() { w.closeAllRepos() })

		targetA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootA, Rel: "repo-a", Initialized: true}
		targetB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootB, Rel: "repo-b", Initialized: true}
		rsA := w.openRepoState(targetA, repoA, rootA, rootA, ".", "repo-a")
		rsB := w.openRepoState(targetB, repoB, rootB, rootB, ".", "repo-b")
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{targetA, targetB}}
		w.activateRepoState(rsA)
		w.git.activeRepo, w.git.hasActiveRepo = targetA, true

		w.applyStatus(rsA, statusResult{seq: 1, st: gitx.Status{Branch: "main", Head: "1111", Files: []gitx.FileStatus{{Path: "a.txt", Index: '.', Worktree: 'M'}}}})
		w.applyStatus(rsB, statusResult{seq: 1, st: gitx.Status{Branch: "dev", Head: "2222", Files: []gitx.FileStatus{{Path: "b.txt", Index: '.', Worktree: 'M'}}}})

		// Populate selection, collapse, active-bound history, and a diff tab belonging to rsB.
		keyB := gitChangeKey(rsB, "b.txt", true)
		w.git.changesSelection.choose([]string{keyB}, 0, false, false)
		collapseKey := gitRepoGroupKey(1, rsA)
		w.git.changesCollapsed = map[string]bool{collapseKey: true}
		w.git.history = []gitx.LogCommit{{Hash: "1111", Subject: "old"}}
		w.git.expandedHash = "1111"
		w.branches.open = true
		w.openGitFileDiffFor(rsB, gitx.FileStatus{Path: "b.txt", Index: '.', Worktree: 'M'})
		diffTab := w.activeTab()
		if diffTab == nil || diffTab.diff == nil || diffTab.diff.repo != rsB {
			t.Fatalf("expected diff tab bound to rsB, got %+v", diffTab)
		}

		// Switch active repo from rsA to rsB without closing rsA.
		w.openDiscoveredRepo(targetB, true)
		if w.git.repoState != rsB || rsA.closed {
			t.Fatalf("switch did not activate rsB or closed rsA: active=%v rsA.closed=%v", w.git.repoState == rsB, rsA.closed)
		}
		if len(w.git.openRepoStates()) != 2 {
			t.Fatalf("open repos after switch = %d; want 2", len(w.git.openRepoStates()))
		}
		// Active-only state must be cleared.
		if len(w.git.history) != 0 || w.git.expandedHash != "" || w.branches.open {
			t.Fatalf("active-bound view state not cleared: history=%d expanded=%q branches=%v",
				len(w.git.history), w.git.expandedHash, w.branches.open)
		}
		// Merged changes selection and collapse must survive switch.
		if !w.git.changesSelection.paths[keyB] || !w.git.changesCollapsed[collapseKey] {
			t.Fatalf("switch cleared merged change state: sel=%v collapsed=%v", w.git.changesSelection.paths, w.git.changesCollapsed)
		}
		// Diff tab belonging to rsB stays valid when switching to rsA and becomes closed only when rsB closes.
		w.openDiscoveredRepo(targetA, true)
		if owner, closed := w.diffRepo(diffTab.diff); closed || owner != rsB {
			t.Fatalf("switching away invalidated rsB diff tab: owner=%v closed=%v", owner == rsB, closed)
		}
		w.closeRepoState(rsB)
		if _, closed := w.diffRepo(diffTab.diff); !closed {
			t.Fatal("closing rsB did not mark its diff tab as closed/not-repo")
		}
	})
}

func TestGitMultiRepoMergedRows(t *testing.T) {
	ws := filepath.FromSlash("/ws")
	parentTarget := gitx.DiscoveredRepo{Kind: gitx.RepoEnclosing, Root: ws, Rel: ".", Initialized: true}
	otherTarget := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: filepath.Join(ws, "apps", "web"), Rel: "apps/web", Parent: ws, Initialized: true}
	subTarget := gitx.DiscoveredRepo{Kind: gitx.RepoSubmodule, Root: filepath.Join(ws, "libs", "ui"), Rel: "libs/ui", Parent: ws, Name: "ui", Initialized: true}

	rsParent := &repoState{
		target: parentTarget, real: parentTarget.Root, repo: &gitx.Repo{},
		status: gitx.Status{Branch: "main"},
		trackedFiles: []gitx.FileStatus{
			{Path: "README.md", Index: '.', Worktree: 'M'},
			{Path: "src/main.go", Index: 'M', Worktree: '.'},
		},
	}
	rsSub := &repoState{
		target: subTarget, real: subTarget.Root, repo: &gitx.Repo{},
		status: gitx.Status{Branch: "v2"},
		trackedFiles: []gitx.FileStatus{
			{Path: "src/main.go", Index: '.', Worktree: 'M'},
		},
	}
	rsOther := &repoState{
		target: otherTarget, real: otherTarget.Root, repo: &gitx.Repo{},
		status: gitx.Status{Branch: "feat"},
		trackedFiles: []gitx.FileStatus{
			{Path: "src/main.go", Index: '.', Worktree: 'M'},
		},
	}

	// Verify discovery ordering puts submodule right after parent, before independent nested repo.
	g := newTestGitState(rsParent)
	g.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{parentTarget, otherTarget, subTarget}}
	g.repos[rsParent.key()] = rsParent
	g.repos[rsSub.key()] = rsSub
	g.repos[rsOther.key()] = rsOther

	ordered := g.orderedOpenRepos()
	if len(ordered) != 3 || ordered[0] != rsParent || ordered[1] != rsSub || ordered[2] != rsOther {
		t.Fatalf("orderedOpenRepos = %v; want [parent, sub, other]", ordered)
	}

	t.Run("grouped flat files", func(t *testing.T) {
		rows := gitMergedChangeRows(ordered, 1, true, false, nil)
		// Expected: header(parent), README.md, src/main.go, header(sub), src/main.go, header(other), src/main.go
		if len(rows) != 7 {
			t.Fatalf("grouped flat row count = %d, want 7: %+v", len(rows), rows)
		}
		if !rows[0].repoHeader() || rows[0].repo != rsParent || rows[0].branch != "main" || len(rows[0].items) != 2 {
			t.Fatalf("parent header = %+v", rows[0])
		}
		if !rows[3].repoHeader() || rows[3].repo != rsSub || rows[3].branch != "v2" || len(rows[3].items) != 1 {
			t.Fatalf("sub header = %+v", rows[3])
		}
		if !rows[5].repoHeader() || rows[5].repo != rsOther || rows[5].branch != "feat" || len(rows[5].items) != 1 {
			t.Fatalf("other header = %+v", rows[5])
		}
		// Identical path "src/main.go" across all 3 repos must have distinct keys.
		keys := map[string]bool{}
		for _, r := range rows {
			k := r.rowKey()
			if keys[k] {
				t.Fatalf("duplicate row key %q in %+v", k, rows)
			}
			keys[k] = true
		}
		// Collapsing parent repo group hides only parent's children.
		collapsed := map[string]bool{rows[0].rowKey(): true}
		collapsedRows := gitMergedChangeRows(ordered, 1, true, false, collapsed)
		if len(collapsedRows) != 5 || !collapsedRows[0].repoHeader() || !collapsedRows[1].repoHeader() || collapsedRows[1].repo != rsSub {
			t.Fatalf("after collapsing parent repo: %+v", collapsedRows)
		}
	})

	t.Run("grouped with directory tree", func(t *testing.T) {
		rows := gitMergedChangeRows(ordered, 1, true, true, nil)
		// parent: header(d=0), dir src(d=1), file main.go(d=2), file README.md(d=1)
		// sub:    header(d=0), dir src(d=1), file main.go(d=2)
		// other:  header(d=0), dir src(d=1), file main.go(d=2)
		if len(rows) != 10 {
			t.Fatalf("grouped+tree row count = %d, want 10: %+v", len(rows), rows)
		}
		parentSrcDir := rows[1]
		subSrcDir := rows[5]
		if !parentSrcDir.directory() || parentSrcDir.depth != 1 || parentSrcDir.repo != rsParent {
			t.Fatalf("parent src dir = %+v", parentSrcDir)
		}
		if !subSrcDir.directory() || subSrcDir.depth != 1 || subSrcDir.repo != rsSub {
			t.Fatalf("sub src dir = %+v", subSrcDir)
		}
		if parentSrcDir.rowKey() == subSrcDir.rowKey() {
			t.Fatalf("directory collapse keys collided across repos: %q", parentSrcDir.rowKey())
		}
		if rows[2].depth != 2 || rows[2].name != "main.go" || rows[2].repo != rsParent {
			t.Fatalf("parent main.go row = %+v", rows[2])
		}
		// Collapsing parent's src directory must not collapse sub's src directory.
		collapsed := map[string]bool{parentSrcDir.rowKey(): true}
		after := gitMergedChangeRows(ordered, 1, true, true, collapsed)
		if len(after) != 9 {
			t.Fatalf("collapsing parent src affected other repos: len=%d, want 9", len(after))
		}
	})

	t.Run("ungrouped flat and ungrouped directory tree", func(t *testing.T) {
		flat := gitMergedChangeRows(ordered, 1, false, false, nil)
		if len(flat) != 4 {
			t.Fatalf("flat row count = %d, want 4", len(flat))
		}
		if flat[0].path != "README.md" || flat[0].repoLabel != "ws" {
			t.Fatalf("flat[0] = %+v; want README.md with repoLabel 'ws'", flat[0])
		}
		seenKeys := map[string]bool{}
		for _, r := range flat {
			if r.repoHeader() || r.repoLabel == "" {
				t.Fatalf("flat row missing repoLabel or unexpected header: %+v", r)
			}
			if seenKeys[r.rowKey()] {
				t.Fatalf("flat row key collision: %q", r.rowKey())
			}
			seenKeys[r.rowKey()] = true
		}

		mergedTree := gitMergedChangeRows(ordered, 1, false, true, nil)
		// dir src(d=0, 3 items), 3x main.go(d=1), README.md(d=0)
		if len(mergedTree) != 5 || !mergedTree[0].directory() || len(mergedTree[0].items) != 3 {
			t.Fatalf("ungrouped+tree rows = %+v", mergedTree)
		}
		if mergedTree[1].rowKey() == mergedTree[2].rowKey() || mergedTree[2].rowKey() == mergedTree[3].rowKey() {
			t.Fatalf("ungrouped+tree file keys collided: %+v", mergedTree[1:4])
		}
	})

	t.Run("single repository preserves bare keys and omits repo labels", func(t *testing.T) {
		single := gitMergedChangeRows([]*repoState{rsParent}, 1, true, false, nil)
		if len(single) != 2 || single[0].repoHeader() || single[0].rowKey() != "README.md" || single[0].repoLabel != "" {
			t.Fatalf("single repo rows = %+v", single)
		}
	})
}

func TestGitMultiRepoCommitPlanAndPreflight(t *testing.T) {
	ws := filepath.FromSlash("/ws")
	parentTarget := gitx.DiscoveredRepo{Kind: gitx.RepoEnclosing, Root: ws, Rel: ".", Initialized: true}
	subTarget := gitx.DiscoveredRepo{Kind: gitx.RepoSubmodule, Root: filepath.Join(ws, "libs", "ui"), Rel: "libs/ui", Parent: ws, Name: "ui", Initialized: true}
	deepSubTarget := gitx.DiscoveredRepo{Kind: gitx.RepoSubmodule, Root: filepath.Join(ws, "libs", "ui", "core"), Rel: "libs/ui/core", Parent: subTarget.Root, Name: "core", Initialized: true}
	siblingTarget := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: filepath.Join(ws, "apps", "web"), Rel: "apps/web", Parent: ws, Initialized: true}

	makeState := func(target gitx.DiscoveredRepo, gen uint64, staged, tracked int, head string, hasLast bool) *repoState {
		return &repoState{
			target:  target,
			real:    target.Root,
			repo:    &gitx.Repo{},
			gen:     gen,
			staged:  staged,
			tracked: tracked,
			hasLast: hasLast,
			status:  gitx.Status{Head: head},
		}
	}

	t.Run("staged repos take precedence and submodules precede parent", func(t *testing.T) {
		rsParent := makeState(parentTarget, 1, 1, 2, "h1", true)
		rsSub := makeState(subTarget, 2, 2, 2, "h2", true)
		rsDeep := makeState(deepSubTarget, 3, 1, 1, "h3", true)
		rsSibling := makeState(siblingTarget, 4, 0, 5, "h4", true) // unstaged only -> excluded

		plan := computeCommitPlan([]*repoState{rsParent, rsSub, rsDeep, rsSibling}, rsParent, true)
		if plan.commitAll || plan.fileCount != 4 {
			t.Fatalf("plan commitAll=%v fileCount=%d; want false, 4", plan.commitAll, plan.fileCount)
		}
		if len(plan.targets) != 3 {
			t.Fatalf("targets len = %d; want 3", len(plan.targets))
		}
		// Order must be deepSub -> sub -> parent.
		if plan.targets[0].repo != rsDeep || plan.targets[1].repo != rsSub || plan.targets[2].repo != rsParent {
			t.Fatalf("commit order = [%s, %s, %s]; want [core, ui, ws]",
				plan.targets[0].name, plan.targets[1].name, plan.targets[2].name)
		}
		if plan.canAmend || plan.amend || plan.amendReason == "" {
			t.Fatalf("multi-repo amend should be disabled with reason: canAmend=%v amend=%v reason=%q",
				plan.canAmend, plan.amend, plan.amendReason)
		}
		if plan.canPush || plan.pushReason == "" {
			t.Fatalf("multi-repo commit-and-push should be disabled with reason: canPush=%v reason=%q",
				plan.canPush, plan.pushReason)
		}
	})

	t.Run("unstaged tracked changes fall back to commit-all across tracked repos", func(t *testing.T) {
		rsParent := makeState(parentTarget, 1, 0, 2, "h1", true)
		rsSub := makeState(subTarget, 2, 0, 3, "h2", true)
		rsClean := makeState(siblingTarget, 3, 0, 0, "h3", true)

		plan := computeCommitPlan([]*repoState{rsParent, rsSub, rsClean}, rsParent, false)
		if !plan.commitAll || plan.fileCount != 5 || len(plan.targets) != 2 {
			t.Fatalf("tracked fallback plan = %+v", plan)
		}
		if plan.targets[0].repo != rsSub || plan.targets[1].repo != rsParent {
			t.Fatalf("submodule must precede parent in commit-all: [%s, %s]", plan.targets[0].name, plan.targets[1].name)
		}
		if plan.canAmend || plan.canPush {
			t.Fatalf("multi-repo tracked plan should disable amend and push: %+v", plan)
		}
	})

	t.Run("single target enables amend and commit-and-push even when multiple repos are open", func(t *testing.T) {
		rsParent := makeState(parentTarget, 1, 0, 2, "h1", true)
		rsSub := makeState(subTarget, 2, 1, 1, "h2", true)

		plan := computeCommitPlan([]*repoState{rsParent, rsSub}, rsParent, true)
		if len(plan.targets) != 1 || plan.targets[0].repo != rsSub {
			t.Fatalf("expected only staged rsSub, got %+v", plan.targets)
		}
		if !plan.canAmend || !plan.amend || !plan.canPush {
			t.Fatalf("single-target plan should allow amend & push: %+v", plan)
		}
	})

	t.Run("preflight catches conflicts, operations, writes, and HEAD changes", func(t *testing.T) {
		rsA := makeState(parentTarget, 1, 1, 1, "headA", true)
		rsB := makeState(siblingTarget, 2, 1, 1, "headB", true)
		plan := computeCommitPlan([]*repoState{rsA, rsB}, rsA, false)

		if reason := preflightCommitTargets(plan.targets); reason != "" {
			t.Fatalf("clean preflight failed: %q", reason)
		}

		// Conflict in rsB.
		rsB.conflicts = 1
		if reason := preflightCommitTargets(plan.targets); reason == "" || !strings.Contains(reason, rsB.displayName()) {
			t.Fatalf("conflict preflight = %q; want error naming %q", reason, rsB.displayName())
		}
		rsB.conflicts = 0

		// Ongoing operation in rsB.
		rsB.status.Operation = gitx.Operation{Kind: gitx.OpRebase}
		if reason := preflightCommitTargets(plan.targets); reason == "" || !strings.Contains(reason, rsB.displayName()) {
			t.Fatalf("operation preflight = %q; want error naming %q", reason, rsB.displayName())
		}
		rsB.status.Operation = gitx.Operation{}

		// In-flight write (busy, remote, pending) in rsB.
		rsB.busy = true
		if reason := preflightCommitTargets(plan.targets); reason == "" || !strings.Contains(reason, rsB.displayName()) {
			t.Fatalf("busy preflight = %q; want error naming %q", reason, rsB.displayName())
		}
		rsB.busy = false
		rsB.pending = map[string]bool{"a.go": true}
		if reason := preflightCommitTargets(plan.targets); reason == "" {
			t.Fatal("pending write preflight succeeded; want failure")
		}
		rsB.pending = nil

		// HEAD changed after click.
		rsB.status.Head = "headB-new"
		if reason := preflightCommitTargets(plan.targets); reason != locales.GitCommitHeadChanged() {
			t.Fatalf("HEAD changed preflight = %q; want %q", reason, locales.GitCommitHeadChanged())
		}
	})
}

func TestGitMultiRepoPartialFailureHandling(t *testing.T) {
	w := newTestWorkbench(t, "")
	const draft = "feat: shared message"
	w.git.msg = draft
	req := multiCommitRequest{message: draft}

	results := gitmulti.Results{
		{Target: gitmulti.Target{Name: "repo-a"}, Err: nil},
		{Target: gitmulti.Target{Name: "repo-b"}, Err: errors.New("gitx: hook rejected: exit status 1")},
		{Target: gitmulti.Target{Name: "repo-c"}, Err: errors.New("gitx: index locked: exit status 128")},
	}

	if got := failedRepoNames(results); !slices.Equal(got, []string{"repo-b", "repo-c"}) {
		t.Fatalf("failedRepoNames = %v; want [repo-b repo-c]", got)
	}

	w.finishMultiCommit(req, results, commitOutcome{})

	// Commit message must be preserved on partial failure.
	if w.git.msg != draft {
		t.Fatalf("w.git.msg = %q; want preserved %q", w.git.msg, draft)
	}
	// Toast must list the failed repositories.
	if len(w.toasts) != 1 || !strings.Contains(w.toasts[0].Title, "repo-b") || !strings.Contains(w.toasts[0].Title, "repo-c") {
		t.Fatalf("partial failure toast = %+v; want repo-b and repo-c", w.toasts)
	}
	// Git output channel must log an error line for each failed repository.
	logs := w.output.lines(outputGit)
	if len(logs) != 2 || !logs[0].err || !logs[1].err ||
		!strings.Contains(logs[0].text, "repo-b") || !strings.Contains(logs[1].text, "repo-c") {
		t.Fatalf("Git output logs = %+v; want 2 error lines for repo-b and repo-c", logs)
	}

	// All-succeeded multi-repo result clears message, records history, and mentions repo count in toast.
	w.toasts = nil
	allOK := gitmulti.Results{
		{Target: gitmulti.Target{Name: "repo-a"}},
		{Target: gitmulti.Target{Name: "repo-b"}},
	}
	w.finishMultiCommit(req, allOK, commitOutcome{message: draft})
	if w.git.msg != "" {
		t.Fatalf("w.git.msg after full success = %q; want empty", w.git.msg)
	}
	if !slices.Contains(w.git.commitEditor.local, draft) {
		t.Fatalf("commit history missing %q: %v", draft, w.git.commitEditor.local)
	}
	wantToast := locales.GitCommitDoneMulti(2, draft)
	if len(w.toasts) != 1 || w.toasts[0].Title != wantToast {
		t.Fatalf("all-success toast = %+v; want %q", w.toasts, wantToast)
	}
}

func TestGitMultiRepoTieredRefresh(t *testing.T) {
	w := newTestWorkbench(t, "")
	ws := t.TempDir()
	rootActive := filepath.Join(ws, "active")
	rootTab := filepath.Join(ws, "withtab")
	rootIdle := filepath.Join(ws, "idle")

	newRepo := func(root, rel string, signaled chan<- struct{}) *repoState {
		rs := &repoState{
			target:  gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: root, Rel: rel, Initialized: true},
			repo:    &gitx.Repo{},
			wsRoot:  ws,
			real:    root,
			sub:     ".",
			repoRel: rel,
			pending: map[string]bool{},
		}
		rs.sched = gitx.NewScheduler(func(context.Context) {
			select {
			case signaled <- struct{}{}:
			default:
			}
		})
		t.Cleanup(func() { rs.sched.Close() })
		w.git.repos[rs.key()] = rs
		return rs
	}

	activeHit := make(chan struct{}, 2)
	tabHit := make(chan struct{}, 2)
	idleHit := make(chan struct{}, 2)

	rsActive := newRepo(rootActive, "active", activeHit)
	rsWithTab := newRepo(rootTab, "withtab", tabHit)
	rsIdle := newRepo(rootIdle, "idle", idleHit)

	w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{rsActive.target, rsWithTab.target, rsIdle.target}}
	w.activateRepoState(rsActive)
	// Open a file tab inside rsWithTab.
	w.tabs = []*docTab{{id: 1, kind: kindText, path: filepath.Join(rootTab, "main.go")}}

	// Working-tree changes hit all three repositories.
	w.gitWorkspaceChanged([]workspace.Change{
		{Path: filepath.Join(rootActive, "a.go"), Op: workspace.Modified},
		{Path: filepath.Join(rootTab, "b.go"), Op: workspace.Modified},
		{Path: filepath.Join(rootIdle, "c.go"), Op: workspace.Modified},
	})

	if !rsIdle.refreshPending.Load() {
		t.Fatal("idle repo should record refreshPending=true on workspace change")
	}
	if rsActive.refreshPending.Load() || rsWithTab.refreshPending.Load() {
		t.Fatalf("immediate repos must not defer refresh: active=%v withTab=%v",
			rsActive.refreshPending.Load(), rsWithTab.refreshPending.Load())
	}

	// Active repo and repo with an open tab refresh immediately after debounce.
	waitSignal(t, activeHit, "active repo refresh")
	waitSignal(t, tabHit, "open-tab repo refresh")

	// Idle repo must NOT have been scheduled yet.
	select {
	case <-idleHit:
		t.Fatal("idle repo with no open tabs refreshed immediately on workspace change")
	default:
	}

	// Window focus flushes the pending refresh for the idle repo.
	w.gitFocused()
	if rsIdle.refreshPending.Load() {
		t.Fatal("gitFocused did not clear refreshPending on idle repo")
	}
	waitSignal(t, idleHit, "idle repo refresh after focus")
}

func TestGitMultiRepoCrossRepoSelectionStage(t *testing.T) {
	w := newTestWorkbench(t, "")
	updates := make(chan func(), 64)
	w.updateFn = func(fn func()) { updates <- fn }

	repoA, rootA, _ := openCommitReadyGitRepo(t, map[string]string{"shared.txt": "base a\n", "only-a.txt": "a\n"})
	repoB, rootB, _ := openCommitReadyGitRepo(t, map[string]string{"shared.txt": "base b\n", "only-b.txt": "b\n"})
	t.Cleanup(func() { w.closeAllRepos() })

	if err := os.WriteFile(filepath.Join(rootA, "shared.txt"), []byte("changed a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootB, "shared.txt"), []byte("changed b\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	targetA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootA, Rel: "repo-a", Initialized: true}
	targetB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootB, Rel: "repo-b", Initialized: true}
	rsA := w.openRepoState(targetA, repoA, rootA, rootA, ".", "repo-a")
	rsB := w.openRepoState(targetB, repoB, rootB, rootB, ".", "repo-b")
	w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{targetA, targetB}}
	w.activateRepoState(rsA)

	stA, err := repoA.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	stB, err := repoB.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	w.applyStatus(rsA, statusResult{seq: 1, st: stA})
	w.applyStatus(rsB, statusResult{seq: 1, st: stB})
	drainTestUpdates(updates)

	keyA := gitChangeKey(rsA, "shared.txt", true)
	keyB := gitChangeKey(rsB, "shared.txt", true)
	if keyA == keyB {
		t.Fatalf("composite keys collided: %q", keyA)
	}
	w.git.changesSelection.replace([]string{keyA, keyB})

	items := w.selectedGitChangeItems()
	if len(items) != 2 {
		t.Fatalf("selectedGitChangeItems = %+v; want 2 items", items)
	}
	groups := groupChangesByRepo(items, w.git.orderedOpenRepos())
	if len(groups) != 2 || groups[0].repo != rsA || groups[1].repo != rsB {
		t.Fatalf("groupChangesByRepo = %+v; want 2 groups [rsA, rsB]", groups)
	}

	// Stage the cross-repo selection and pump updates until both repos finish.
	w.stageChangeItems(items, false)
	deadline := time.After(10 * time.Second)
	for rsA.busy || rsB.busy {
		select {
		case fn := <-updates:
			fn()
		case <-deadline:
			t.Fatalf("timed out waiting for cross-repo stage: rsA.busy=%v rsB.busy=%v", rsA.busy, rsB.busy)
		}
	}
	drainTestUpdates(updates)

	afterA, err := repoA.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	afterB, err := repoB.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(afterA.Files) != 1 || checkOf(afterA.Files[0]) != ui.CheckOn {
		t.Fatalf("repoA shared.txt not staged: %+v", afterA.Files)
	}
	if len(afterB.Files) != 1 || checkOf(afterB.Files[0]) != ui.CheckOn {
		t.Fatalf("repoB shared.txt not staged: %+v", afterB.Files)
	}
}

func TestGitMultiRepoRealCommitAndHookFailure(t *testing.T) {
	t.Run("commits staged changes in both repos with identical message", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		updates := make(chan func(), 64)
		w.updateFn = func(fn func()) { updates <- fn }

		repoA, rootA, _ := openCommitReadyGitRepo(t, map[string]string{"a.txt": "v1\n"})
		repoB, rootB, _ := openCommitReadyGitRepo(t, map[string]string{"b.txt": "v1\n"})
		t.Cleanup(func() { w.closeAllRepos() })

		if err := os.WriteFile(filepath.Join(rootA, "a.txt"), []byte("v2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(rootB, "b.txt"), []byte("v2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := repoA.Stage(t.Context(), "a.txt"); err != nil {
			t.Fatal(err)
		}
		if err := repoB.Stage(t.Context(), "b.txt"); err != nil {
			t.Fatal(err)
		}

		targetA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootA, Rel: "repo-a", Initialized: true}
		targetB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootB, Rel: "repo-b", Initialized: true}
		rsA := w.openRepoState(targetA, repoA, rootA, rootA, ".", "repo-a")
		rsB := w.openRepoState(targetB, repoB, rootB, rootB, ".", "repo-b")
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{targetA, targetB}}
		w.activateRepoState(rsA)

		stA, err := repoA.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		stB, err := repoB.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		headA, headB := stA.Head, stB.Head
		w.applyStatus(rsA, statusResult{seq: 1, st: stA})
		w.applyStatus(rsB, statusResult{seq: 1, st: stB})
		drainTestUpdates(updates)

		const msg = "feat: synchronized cross-repo commit"
		w.git.commitEditor.loaded = true
		w.git.msg = msg
		w.commit(commitPlain)

		if !rsA.busy || !rsB.busy {
			t.Fatalf("expected both repos marked busy during commit: rsA=%v rsB=%v", rsA.busy, rsB.busy)
		}
		deadline := time.After(15 * time.Second)
		for rsA.busy || rsB.busy {
			select {
			case fn := <-updates:
				fn()
			case <-deadline:
				t.Fatalf("timed out waiting for cross-repo commit")
			}
		}
		drainTestUpdates(updates)

		if rsA.status.Head == headA || rsB.status.Head == headB {
			t.Fatalf("HEAD did not advance in both repos: A=%q (was %q), B=%q (was %q)",
				rsA.status.Head, headA, rsB.status.Head, headB)
		}
		lastA, err := repoA.LastCommit(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		lastB, err := repoB.LastCommit(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if lastA.Subject != msg || lastB.Subject != msg {
			t.Fatalf("commit subjects = (%q, %q); want %q", lastA.Subject, lastB.Subject, msg)
		}
		if w.git.msg != "" {
			t.Fatalf("commit message not cleared after full success: %q", w.git.msg)
		}
		wantToast := locales.GitCommitDoneMulti(2, msg)
		if len(w.toasts) == 0 || w.toasts[len(w.toasts)-1].Title != wantToast {
			t.Fatalf("toasts = %+v; want %q", w.toasts, wantToast)
		}
	})

	t.Run("rejecting pre-commit hook in one repo does not stop the other repo", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		updates := make(chan func(), 64)
		w.updateFn = func(fn func()) { updates <- fn }

		repoReject, rootReject, _ := openCommitReadyGitRepo(t, map[string]string{"r.txt": "v1\n"})
		repoOK, rootOK, _ := openCommitReadyGitRepo(t, map[string]string{"o.txt": "v1\n"})
		t.Cleanup(func() { w.closeAllRepos() })

		hooksDir := filepath.Join(repoReject.GitDir(), "hooks")
		if err := os.MkdirAll(hooksDir, 0o755); err != nil {
			t.Fatal(err)
		}
		hookPath := filepath.Join(hooksDir, "pre-commit")
		if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho 'rejected by test hook' >&2\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(rootReject, "r.txt"), []byte("v2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(rootOK, "o.txt"), []byte("v2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := repoReject.Stage(t.Context(), "r.txt"); err != nil {
			t.Fatal(err)
		}
		if err := repoOK.Stage(t.Context(), "o.txt"); err != nil {
			t.Fatal(err)
		}

		targetReject := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootReject, Rel: "repo-reject", Initialized: true}
		targetOK := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootOK, Rel: "repo-ok", Initialized: true}
		rsReject := w.openRepoState(targetReject, repoReject, rootReject, rootReject, ".", "repo-reject")
		rsOK := w.openRepoState(targetOK, repoOK, rootOK, rootOK, ".", "repo-ok")
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{targetReject, targetOK}}
		w.activateRepoState(rsReject)

		stReject, err := repoReject.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		stOK, err := repoOK.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		headReject, headOK := stReject.Head, stOK.Head
		w.applyStatus(rsReject, statusResult{seq: 1, st: stReject})
		w.applyStatus(rsOK, statusResult{seq: 1, st: stOK})
		drainTestUpdates(updates)

		const msg = "feat: partial commit test"
		w.git.commitEditor.loaded = true
		w.git.msg = msg
		w.commit(commitPlain)

		deadline := time.After(15 * time.Second)
		for rsReject.busy || rsOK.busy {
			select {
			case fn := <-updates:
				fn()
			case <-deadline:
				t.Fatalf("timed out waiting for partial cross-repo commit")
			}
		}
		drainTestUpdates(updates)

		if rsReject.status.Head != headReject {
			t.Fatalf("rejected repo HEAD unexpectedly changed: %q -> %q", headReject, rsReject.status.Head)
		}
		if rsOK.status.Head == headOK {
			t.Fatalf("healthy repo HEAD did not advance: still %q", headOK)
		}
		lastOK, err := repoOK.LastCommit(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if lastOK.Subject != msg {
			t.Fatalf("healthy repo commit subject = %q; want %q", lastOK.Subject, msg)
		}
		// Partial failure must keep commit message and notify failed repo name.
		if w.git.msg != msg {
			t.Fatalf("partial failure did not retain commit message: got %q, want %q", w.git.msg, msg)
		}
		rejectName := rsReject.displayName()
		if len(w.toasts) == 0 || !strings.Contains(w.toasts[len(w.toasts)-1].Title, rejectName) {
			t.Fatalf("partial failure toast = %+v; want repo name %q", w.toasts, rejectName)
		}
		logs := w.output.lines(outputGit)
		foundErrLog := false
		for _, l := range logs {
			if l.err && strings.Contains(l.text, rejectName) {
				foundErrLog = true
				break
			}
		}
		if !foundErrLog {
			t.Fatalf("expected Git output channel error log for %q; got %+v", rejectName, logs)
		}
	})
}
