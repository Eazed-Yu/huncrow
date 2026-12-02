package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/workspace"
)

func initTempGitAt(t *testing.T, dir string, files map[string]string) (*gitx.Repo, string, func(...string)) {
	t.Helper()
	bin, err := gitx.Detect(os.Environ(), "")
	if err != nil {
		t.Skip(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command(bin.Path, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=RepoFor Test",
			"GIT_AUTHOR_EMAIL=repofor@example.test",
			"GIT_COMMITTER_NAME=RepoFor Test",
			"GIT_COMMITTER_EMAIL=repofor@example.test",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
		}
	}
	runGit("init", "-q", "--template=")
	runGit("config", "user.name", "RepoFor Test")
	runGit("config", "user.email", "repofor@example.test")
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
	return repo, repo.Root(), runGit
}

func waitUpdateUntil(t *testing.T, updates <-chan func(), cond func() bool, desc string) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for !cond() {
		select {
		case fn := <-updates:
			fn()
		case <-deadline:
			t.Fatalf("timed out waiting for %s", desc)
		}
	}
}

func TestGitRepoForLookup(t *testing.T) {
	t.Run("nested repos pick innermost and unopened children return nil", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		ws := t.TempDir()
		if realWS, err := filepath.EvalSymlinks(ws); err == nil {
			ws = realWS
		}
		outerRepo, outerRoot, _ := initTempGitAt(t, ws, map[string]string{"root.go": "package root\n"})
		nestedDir := filepath.Join(ws, "apps", "web")
		nestedRepo, nestedRoot, _ := initTempGitAt(t, nestedDir, map[string]string{"web.go": "package web\n"})
		deepDir := filepath.Join(nestedDir, "pkg", "core")
		deepRepo, deepRoot, _ := initTempGitAt(t, deepDir, map[string]string{"core.go": "package core\n"})

		consentDir := filepath.Join(ws, "external-child")
		uninitDir := filepath.Join(ws, "libs", "uninit")
		ignoredDir := filepath.Join(ws, "vendor", "ignored-repo")

		tOuter := gitx.DiscoveredRepo{Kind: gitx.RepoEnclosing, Root: outerRoot, Rel: ".", Initialized: true}
		tNested := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: nestedRoot, Rel: "apps/web", Parent: outerRoot, Initialized: true}
		tDeep := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: deepRoot, Rel: "apps/web/pkg/core", Parent: nestedRoot, Initialized: true}
		tConsent := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: consentDir, Rel: "external-child", Parent: outerRoot, Initialized: true, NeedsConsent: true}
		tUninit := gitx.DiscoveredRepo{Kind: gitx.RepoSubmodule, Root: uninitDir, Rel: "libs/uninit", Parent: outerRoot, Initialized: false}

		rsOuter := w.openRepoState(tOuter, outerRepo, ws, outerRoot, ".", ".")
		rsNested := w.openRepoState(tNested, nestedRepo, ws, nestedRoot, ".", "apps/web")
		rsDeep := w.openRepoState(tDeep, deepRepo, ws, deepRoot, ".", "apps/web/pkg/core")
		t.Cleanup(func() { w.closeAllRepos() })

		w.activateRepoState(rsOuter)
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{tOuter, tNested, tDeep, tConsent, tUninit}}
		w.git.ignoredRepos = []string{"vendor/ignored-repo"}
		w.git.invalidateRepoForCache()

		if got := w.git.repoFor(filepath.Join(ws, "root.go")); got != rsOuter {
			t.Fatalf("root file repo = %v; want rsOuter", got)
		}
		if got := w.git.repoFor(filepath.Join(nestedDir, "web.go")); got != rsNested {
			t.Fatalf("nested file repo = %v; want rsNested", got)
		}
		if got := w.git.repoFor(filepath.Join(deepDir, "core.go")); got != rsDeep {
			t.Fatalf("deeply nested file repo = %v; want rsDeep", got)
		}

		// Files inside unopened child repos must return nil, never falling back to outer.
		for _, unopened := range []struct {
			name string
			path string
		}{
			{"needs-consent", filepath.Join(consentDir, "a.go")},
			{"uninitialized submodule", filepath.Join(uninitDir, "b.go")},
			{"ignored child repo", filepath.Join(ignoredDir, "c.go")},
		} {
			if got := w.git.repoFor(unopened.path); got != nil {
				t.Fatalf("repoFor(%s: %q) = %v; want nil", unopened.name, unopened.path, got)
			}
		}

		// Files outside workspace and outside all repos must return nil.
		outside := filepath.Join(t.TempDir(), "outside.go")
		if got := w.git.repoFor(outside); got != nil {
			t.Fatalf("repoFor(outside) = %v; want nil", got)
		}

		// Case-insensitivity on darwin and windows.
		if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
			upper := filepath.Join(ws, "APPS", "WEB", "WEB.GO")
			if got := w.git.repoFor(upper); got != rsNested {
				t.Fatalf("case-folded repoFor(%q) = %v; want rsNested", upper, got)
			}
			upperIgnored := filepath.Join(ws, "VENDOR", "IGNORED-REPO", "c.go")
			if got := w.git.repoFor(upperIgnored); got != nil {
				t.Fatalf("case-folded ignored repoFor(%q) = %v; want nil", upperIgnored, got)
			}
		}

		// Cache populates and invalidates when repository set changes.
		deepFile := filepath.Join(deepDir, "core.go")
		if got := w.git.repoFor(deepFile); got != rsDeep {
			t.Fatalf("cached repoFor(deepFile) = %v; want rsDeep", got)
		}
		if len(w.git.repoForCache) == 0 {
			t.Fatal("expected repoForCache to be populated")
		}
		// Closing rsDeep while tDeep remains in discovery leaves deepDir as an
		// unopened child repo -> repoFor must invalidate cache and return nil.
		w.closeRepoState(rsDeep)
		if got := w.git.repoFor(deepFile); got != nil {
			t.Fatalf("after closing rsDeep, repoFor(deepFile) = %v; want nil", got)
		}
		// Removing tDeep from discovery allows deepFile to fall back to rsNested.
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{tOuter, tNested, tConsent, tUninit}}
		w.git.invalidateRepoForCache()
		if got := w.git.repoFor(deepFile); got != rsNested {
			t.Fatalf("after removing tDeep from discovery, repoFor(deepFile) = %v; want rsNested", got)
		}
	})

	t.Run("workspace inside enclosing repository", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		outerDir := t.TempDir()
		if realOuter, err := filepath.EvalSymlinks(outerDir); err == nil {
			outerDir = realOuter
		}
		outerRepo, outerRoot, _ := initTempGitAt(t, outerDir, map[string]string{
			"top.go":              "package top\n",
			"packages/sub/app.go": "package sub\n",
		})
		ws := filepath.Join(outerRoot, "packages", "sub")
		nestedDir := filepath.Join(ws, "child")
		nestedRepo, nestedRoot, _ := initTempGitAt(t, nestedDir, map[string]string{"c.go": "package child\n"})

		tOuter := gitx.DiscoveredRepo{Kind: gitx.RepoEnclosing, Root: outerRoot, Rel: ".", Initialized: true}
		tNested := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: nestedRoot, Rel: "child", Parent: outerRoot, Initialized: true}

		rsOuter := w.openRepoState(tOuter, outerRepo, ws, outerRoot, "packages/sub", ".")
		rsNested := w.openRepoState(tNested, nestedRepo, ws, nestedRoot, ".", "child")
		t.Cleanup(func() { w.closeAllRepos() })

		w.activateRepoState(rsOuter)
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{tOuter, tNested}}
		w.git.invalidateRepoForCache()

		if got := w.git.repoFor(filepath.Join(ws, "app.go")); got != rsOuter {
			t.Fatalf("repoFor(in-workspace file) = %v; want rsOuter", got)
		}
		if got := w.git.repoFor(filepath.Join(nestedDir, "c.go")); got != rsNested {
			t.Fatalf("repoFor(nested inside sub-workspace) = %v; want rsNested", got)
		}
		if got := w.git.repoFor(filepath.Join(t.TempDir(), "elsewhere.go")); got != nil {
			t.Fatalf("repoFor(outside enclosing repo) = %v; want nil", got)
		}
	})
}

func TestGitRepoForTabBaseAndBlame(t *testing.T) {
	w := newTestWorkbench(t, "")
	updates := make(chan func(), 128)
	w.updateFn = func(fn func()) { updates <- fn }
	w.trust.ctx = context.Background()

	ws := t.TempDir()
	if realWS, err := filepath.EvalSymlinks(ws); err == nil {
		ws = realWS
	}
	dirA := filepath.Join(ws, "repo-a")
	dirB := filepath.Join(ws, "repo-b")
	repoA, rootA, runGitA := initTempGitAt(t, dirA, map[string]string{"a.txt": "alpha-v1\n"})
	repoB, rootB, _ := initTempGitAt(t, dirB, map[string]string{"b.txt": "beta-v1\n"})

	tA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootA, Rel: "repo-a", Initialized: true}
	tB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootB, Rel: "repo-b", Initialized: true}
	rsA := w.openRepoState(tA, repoA, ws, rootA, ".", "repo-a")
	rsB := w.openRepoState(tB, repoB, ws, rootB, ".", "repo-b")
	t.Cleanup(func() { w.closeAllRepos() })

	w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{tA, tB}}
	w.activateRepoState(rsA)
	w.git.activeRepo, w.git.hasActiveRepo = tA, true

	stA1, err := repoA.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	stB1, err := repoB.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	w.applyStatus(rsA, statusResult{seq: 1, st: stA1})
	w.applyStatus(rsB, statusResult{seq: 1, st: stB1})

	pathA := filepath.Join(rootA, "a.txt")
	pathB := filepath.Join(rootB, "b.txt")
	tabA := &docTab{id: 1, kind: kindText, path: pathA, st: &editor.State{Buffer: editor.NewBuffer("alpha-v1\n")}}
	tabB := &docTab{id: 2, kind: kindText, path: pathB, st: &editor.State{Buffer: editor.NewBuffer("beta-v1\n")}}
	w.tabs = []*docTab{tabA, tabB}
	w.active = tabA.id

	// Verify file target and blame identity route to each tab's own repo even while rsA is active.
	targetB := w.gitFileTarget(pathB, false, tabB)
	if targetB.reason != "" || targetB.repo != rsB || targetB.rel != "b.txt" {
		t.Fatalf("gitFileTarget(tabB) = %+v; want reason=\"\" repo=rsB rel=b.txt", targetB)
	}
	blameIDB := w.blameIdentity(tabB)
	if blameIDB.repo != rsB || blameIDB.rel != "b.txt" || blameIDB.head != stB1.Head {
		t.Fatalf("blameIdentity(tabB) = %+v; want repo=rsB rel=b.txt head=%q", blameIDB, stB1.Head)
	}

	// Load gutter bases for both tabs.
	w.loadBase(tabA)
	w.loadBase(tabB)
	waitUpdateUntil(t, updates, func() bool {
		return tabA.st.DiffBase != nil && tabB.st.DiffBase != nil
	}, "initial tab bases")

	if tabA.baseRepo != rsA || tabA.st.DiffBase.String() != "alpha-v1\n" {
		t.Fatalf("tabA base = (repo=%v, text=%q); want rsA / alpha-v1", tabA.baseRepo == rsA, tabA.st.DiffBase.String())
	}
	if tabB.baseRepo != rsB || tabB.st.DiffBase.String() != "beta-v1\n" {
		t.Fatalf("tabB base = (repo=%v, text=%q); want rsB / beta-v1", tabB.baseRepo == rsB, tabB.st.DiffBase.String())
	}

	// Record blame state on tabB so we verify active repo switch preserves it.
	tabB.blame.open = true
	tabB.blame.key = blameKey{blameIdentity: blameIDB, buffer: tabB.st.Buffer, version: tabB.st.Buffer.Version()}

	// Commit a new version in repo A and apply status with new HEAD.
	if err := os.WriteFile(pathA, []byte("alpha-v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitA("add", "a.txt")
	runGitA("commit", "-q", "-m", "v2")
	stA2, err := repoA.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if stA2.Head == stA1.Head {
		t.Fatal("expected repo A HEAD to advance")
	}
	baseGenABefore := tabA.baseGen
	baseGenBBefore := tabB.baseGen

	w.applyStatus(rsA, statusResult{seq: 2, st: stA2})
	if tabA.baseGen <= baseGenABefore {
		t.Fatalf("repo A HEAD change did not reload tabA base: before=%d after=%d", baseGenABefore, tabA.baseGen)
	}
	if tabB.baseGen != baseGenBBefore {
		t.Fatalf("repo A HEAD change unexpectedly reloaded tabB base: before=%d after=%d", baseGenBBefore, tabB.baseGen)
	}
	waitUpdateUntil(t, updates, func() bool {
		return tabA.st.DiffBase != nil && tabA.st.DiffBase.String() == "alpha-v2\n"
	}, "tabA reloaded base")
	if tabA.baseHead != stA2.Head {
		t.Fatalf("tabA.baseHead = %q; want %q", tabA.baseHead, stA2.Head)
	}

	// Switching active repo must NOT clear tabB's base or blame.
	w.openDiscoveredRepo(tB, true)
	w.openDiscoveredRepo(tA, true)
	if tabB.st.DiffBase == nil || tabB.baseRepo != rsB || !tabB.blame.open {
		t.Fatalf("switching active repo cleared tabB state: base=%v baseRepo=%v blameOpen=%v",
			tabB.st.DiffBase != nil, tabB.baseRepo == rsB, tabB.blame.open)
	}

	// Closing repo B must clear tabB's base and blame, while leaving tabA intact.
	w.closeRepoState(rsB)
	if tabB.st.DiffBase != nil || tabB.baseRepo != nil || tabB.blame.open {
		t.Fatalf("closing rsB did not clear tabB state: base=%v baseRepo=%v blameOpen=%v",
			tabB.st.DiffBase != nil, tabB.baseRepo != nil, tabB.blame.open)
	}
	if tabA.st.DiffBase == nil || tabA.baseRepo != rsA || tabA.st.DiffBase.String() != "alpha-v2\n" {
		t.Fatalf("closing rsB disturbed tabA base: base=%v baseRepo=%v", tabA.st.DiffBase != nil, tabA.baseRepo == rsA)
	}
}

func TestGitRepoForMergedTreeMarks(t *testing.T) {
	w := newTestWorkbench(t, "")
	ws := filepath.FromSlash("/ws")
	rootA := filepath.Join(ws, "apps", "a")
	rootB := filepath.Join(ws, "apps", "b")
	rootC := filepath.Join(ws, "apps", "c")
	subOpenRoot := filepath.Join(ws, "libs", "ui")
	subClosedRoot := filepath.Join(ws, "libs", "closed")

	tParent := gitx.DiscoveredRepo{Kind: gitx.RepoEnclosing, Root: ws, Rel: ".", Initialized: true}
	tA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootA, Rel: "apps/a", Parent: ws, Initialized: true}
	tB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootB, Rel: "apps/b", Parent: ws, Initialized: true}
	tC := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootC, Rel: "apps/c", Parent: ws, Initialized: true}
	tSubOpen := gitx.DiscoveredRepo{Kind: gitx.RepoSubmodule, Root: subOpenRoot, Rel: "libs/ui", Parent: ws, Initialized: true}
	tSubClosed := gitx.DiscoveredRepo{Kind: gitx.RepoSubmodule, Root: subClosedRoot, Rel: "libs/closed", Parent: ws, Initialized: false}

	rsParent := w.openRepoState(tParent, &gitx.Repo{}, ws, ws, ".", ".")
	rsA := w.openRepoState(tA, &gitx.Repo{}, ws, rootA, ".", "apps/a")
	rsB := w.openRepoState(tB, &gitx.Repo{}, ws, rootB, ".", "apps/b")
	rsC := w.openRepoState(tC, &gitx.Repo{}, ws, rootC, ".", "apps/c")
	rsSubOpen := w.openRepoState(tSubOpen, &gitx.Repo{}, ws, subOpenRoot, ".", "libs/ui")
	t.Cleanup(func() { w.closeAllRepos() })

	w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{tParent, tA, tB, tC, tSubOpen, tSubClosed}}
	w.activateRepoState(rsParent)

	// Step 1: rsA has an added file, rsB has a modified file; open submodule has only Modified/Untracked in parent (no CommitChanged),
	// while the submodule itself has an untracked (markAdded) file; closed submodule has Modified in parent.
	w.applyStatus(rsA, statusResult{seq: 1, st: gitx.Status{Files: []gitx.FileStatus{
		{Path: "new.go", Index: '?', Worktree: '?'},
	}}})
	w.applyStatus(rsB, statusResult{seq: 1, st: gitx.Status{Files: []gitx.FileStatus{
		{Path: "edit.go", Index: '.', Worktree: 'M'},
	}}})
	w.applyStatus(rsSubOpen, statusResult{seq: 1, st: gitx.Status{Files: []gitx.FileStatus{
		{Path: "fresh.txt", Index: '?', Worktree: '?'},
	}}})
	w.applyStatus(rsParent, statusResult{seq: 1, st: gitx.Status{Files: []gitx.FileStatus{
		{Path: "libs/ui", Index: '.', Worktree: 'M', Submodule: true, SubmoduleState: gitx.SubmoduleState{Modified: true, Untracked: true}},
		{Path: "libs/closed", Index: '.', Worktree: 'M', Submodule: true, SubmoduleState: gitx.SubmoduleState{Modified: true}},
	}}})

	fileA := filepath.Join(rootA, "new.go")
	fileB := filepath.Join(rootB, "edit.go")
	fileSub := filepath.Join(subOpenRoot, "fresh.txt")
	appsDir := filepath.Join(ws, "apps")
	libsDir := filepath.Join(ws, "libs")

	// Both repos' file marks must appear in the merged tree map, while per-repo marks stay isolated.
	if got := w.git.treeFileMark(fileA); got.kind != markAdded {
		t.Fatalf("treeFileMark(fileA) = %+v; want markAdded", got)
	}
	if got := w.git.treeFileMark(fileB); got.kind != markModified {
		t.Fatalf("treeFileMark(fileB) = %+v; want markModified", got)
	}
	if _, leaked := rsParent.marks[fileA]; leaked {
		t.Fatal("rsParent.marks should stay isolated from rsA")
	}

	// Directory bubbling priority across repos: markAdded (apps/a) + markModified (apps/b) -> markModified on apps/.
	if got := w.git.treeDirMark(rootA); got != markAdded {
		t.Fatalf("treeDirMark(apps/a) = %v; want markAdded", got)
	}
	if got := w.git.treeDirMark(appsDir); got != markModified {
		t.Fatalf("treeDirMark(apps) = %v; want markModified", got)
	}

	// Open submodule with only Modified/Untracked (CommitChanged == false): parent's M mark is suppressed,
	// so libs/ui shows the submodule's own bubbled markAdded instead of parent's markModified.
	if got := w.git.treeFileMark(subOpenRoot); got.kind != markNone {
		t.Fatalf("open submodule without CommitChanged should not carry parent file mark, got %+v", got)
	}
	if got := w.git.treeFileMark(fileSub); got.kind != markAdded {
		t.Fatalf("treeFileMark(fileSub) = %+v; want markAdded", got)
	}
	if got := w.git.treeDirMark(subOpenRoot); got != markAdded {
		t.Fatalf("treeDirMark(libs/ui) = %v; want markAdded (bubbled from submodule)", got)
	}

	// Unopened submodule keeps existing behavior (parent's file mark + parent dir bubbling).
	if got := w.git.treeFileMark(subClosedRoot); got.kind != markModified {
		t.Fatalf("unopened submodule treeFileMark = %+v; want markModified", got)
	}
	if got := w.git.treeDirMark(libsDir); got != markModified {
		t.Fatalf("treeDirMark(libs) = %v; want markModified", got)
	}

	// Step 2: Conflict in apps/c overrides modified on shared parent directory apps/.
	w.applyStatus(rsC, statusResult{seq: 1, st: gitx.Status{Files: []gitx.FileStatus{
		{Path: "boom.go", Conflict: true, Index: 'U', Worktree: 'U'},
	}}})
	if got := w.git.treeDirMark(appsDir); got != markConflict {
		t.Fatalf("treeDirMark(apps) with conflict = %v; want markConflict", got)
	}

	// Step 3: Clean open submodule + CommitChanged == true in parent -> submodule dir carries parent's markModified.
	w.applyStatus(rsSubOpen, statusResult{seq: 2, st: gitx.Status{}})
	w.applyStatus(rsParent, statusResult{seq: 2, st: gitx.Status{Files: []gitx.FileStatus{
		{Path: "libs/ui", Index: '.', Worktree: 'M', Submodule: true, SubmoduleState: gitx.SubmoduleState{CommitChanged: true}},
	}}})
	if got := w.git.treeDirMark(subOpenRoot); got != markModified {
		t.Fatalf("open submodule with CommitChanged treeDirMark = %v; want markModified", got)
	}
	if got := w.git.treeFileMark(subOpenRoot); got.kind != markModified {
		t.Fatalf("open submodule with CommitChanged treeFileMark = %+v; want markModified", got)
	}
	if got := w.git.treeDirMark(libsDir); got != markModified {
		t.Fatalf("treeDirMark(libs) with CommitChanged = %v; want markModified", got)
	}

	// Step 4: Clean open submodule + only Modified (CommitChanged == false) -> no mark on submodule dir.
	w.applyStatus(rsParent, statusResult{seq: 3, st: gitx.Status{Files: []gitx.FileStatus{
		{Path: "libs/ui", Index: '.', Worktree: 'M', Submodule: true, SubmoduleState: gitx.SubmoduleState{Modified: true}},
	}}})
	if got := w.git.treeDirMark(subOpenRoot); got != markNone {
		t.Fatalf("clean open submodule without CommitChanged treeDirMark = %v; want markNone", got)
	}
}

func TestGitRepoForFollowAndPin(t *testing.T) {
	w := newTestWorkbench(t, "")
	updates := make(chan func(), 64)
	w.updateFn = func(fn func()) { updates <- fn }
	w.trust.ctx = context.Background()

	wsDir := t.TempDir()
	if realWS, err := filepath.EvalSymlinks(wsDir); err == nil {
		wsDir = realWS
	}
	ws, err := workspace.Open(wsDir, workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	w.ws = ws

	dirA := filepath.Join(wsDir, "repo-a")
	dirB := filepath.Join(wsDir, "repo-b")
	repoA, rootA, _ := initTempGitAt(t, dirA, map[string]string{"a.txt": "a\n"})
	repoB, rootB, _ := initTempGitAt(t, dirB, map[string]string{"b.txt": "b\n"})

	tA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootA, Rel: "repo-a", Initialized: true}
	tB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootB, Rel: "repo-b", Initialized: true}
	rsA := w.openRepoState(tA, repoA, wsDir, rootA, ".", "repo-a")
	rsB := w.openRepoState(tB, repoB, wsDir, rootB, ".", "repo-b")
	t.Cleanup(func() { w.closeAllRepos() })

	w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{tA, tB}}
	w.activateRepoState(rsA)
	w.git.activeRepo, w.git.hasActiveRepo = tA, true
	w.git.savedRepo = tA.Rel

	w.applyStatus(rsA, statusResult{seq: 1, st: gitx.Status{Branch: "main", Head: "1111"}})
	w.applyStatus(rsB, statusResult{seq: 1, st: gitx.Status{Branch: "feature", Head: "2222"}})

	// Inject deterministic timer hook for follow debounce.
	var scheduled []func()
	w.git.followAfterFunc = func(_ time.Duration, fn func()) *time.Timer {
		scheduled = append(scheduled, fn)
		return time.NewTimer(time.Hour)
	}

	tabA := &docTab{id: 1, kind: kindText, path: filepath.Join(rootA, "a.txt")}
	tabB := &docTab{id: 2, kind: kindText, path: filepath.Join(rootB, "b.txt")}
	tabSettings := &docTab{id: 3, kind: kindSettings}
	w.tabs = []*docTab{tabA, tabB, tabSettings}

	// Activate tabA (same repo as active rsA): no follow timer scheduled.
	w.activate(tabA.id, false)
	if len(scheduled) != 0 {
		t.Fatalf("activating tab in already-active repo scheduled %d timers; want 0", len(scheduled))
	}
	if got := w.statusRepo(); got != rsA {
		t.Fatalf("statusRepo on tabA = %v; want rsA", got)
	}

	// Switch to tabB while unpinned: schedules one debounced follow timer, statusRepo immediately reflects rsB.
	w.activate(tabB.id, false)
	if len(scheduled) != 1 {
		t.Fatalf("activating tabB scheduled %d timers; want 1", len(scheduled))
	}
	if got := w.statusRepo(); got != rsB {
		t.Fatalf("statusRepo on tabB = %v; want rsB", got)
	}
	// Calling noteActiveEditorChanged again without tab/group/path change (simulating typing) must not reschedule.
	w.noteActiveEditorChanged()
	if len(scheduled) != 1 {
		t.Fatalf("unchanged editor event rescheduled timer: %d", len(scheduled))
	}
	// Fire the debounced callback and drain the UI update -> active repo switches to rsB without closing rsA.
	scheduled[0]()
	waitUpdateUntil(t, updates, func() bool { return w.git.repoState == rsB }, "followActiveEditorRepo to rsB")
	if rsA.closed || len(w.git.openRepoStates()) != 2 {
		t.Fatalf("follow closed another repo: rsA.closed=%v open=%d", rsA.closed, len(w.git.openRepoStates()))
	}
	if w.git.savedRepo != "repo-b" {
		t.Fatalf("savedRepo after follow = %q; want repo-b", w.git.savedRepo)
	}

	// Non-repo tab falls back statusRepo to Git panel's active repo (rsB).
	w.activate(tabSettings.id, false)
	if got := w.statusRepo(); got != rsB {
		t.Fatalf("statusRepo on settings tab = %v; want active panel repo rsB", got)
	}

	// Pinning stops panel following, while statusRepo and branch picker still follow active editor file.
	w.setGitRepoPinned(true)
	scheduledBefore := len(scheduled)
	w.activate(tabA.id, false)
	if len(scheduled) != scheduledBefore {
		t.Fatalf("pinned mode unexpectedly scheduled follow timer")
	}
	w.followActiveEditorRepo()
	if w.git.repoState != rsB {
		t.Fatalf("pinned panel switched active repo to %v; want rsB", w.git.repoState)
	}
	if got := w.statusRepo(); got != rsA {
		t.Fatalf("pinned statusRepo on tabA = %v; want rsA", got)
	}
	w.toggleBranches()
	if !w.branches.open || w.branchRepo() != rsA {
		t.Fatalf("branch picker did not bind to statusRepo rsA: open=%v repo=%v", w.branches.open, w.branchRepo() == rsA)
	}
	w.branches.open = false

	// Manual selection in repo picker auto-pins and switches active repo.
	w.setGitRepoPinned(false)
	w.chooseRepoEntry(tA)
	if !w.git.repoPinned {
		t.Fatal("manual chooseRepoEntry did not auto-pin repository")
	}
	if w.git.repoState != rsA || w.git.savedRepo != "repo-a" {
		t.Fatalf("chooseRepoEntry did not switch to rsA: active=%v savedRepo=%q", w.git.repoState == rsA, w.git.savedRepo)
	}

	// Session state saves, compares, and restores GitRepoPinned alongside GitRepo.
	saved := w.sessionState()
	if !saved.GitRepoPinned || saved.GitRepo != "repo-a" {
		t.Fatalf("sessionState = (GitRepo=%q, GitRepoPinned=%v); want (repo-a, true)", saved.GitRepo, saved.GitRepoPinned)
	}
	unpinnedCopy := saved
	unpinnedCopy.GitRepoPinned = false
	if sessionEqual(saved, unpinnedCopy) {
		t.Fatal("sessionEqual failed to detect GitRepoPinned change")
	}

	w2 := newTestWorkbench(t, "")
	w2.ws = ws
	w2.restoreSession(session.State{GitRepo: "repo-a", GitRepoPinned: true})
	if !w2.git.repoPinned || w2.git.savedRepo != "repo-a" {
		t.Fatalf("restoreSession = (savedRepo=%q, repoPinned=%v); want (repo-a, true)", w2.git.savedRepo, w2.git.repoPinned)
	}
	w2.finishCloseFolder()
	if w2.git.repoPinned || w2.git.savedRepo != "" {
		t.Fatalf("finishCloseFolder did not clear pin state: savedRepo=%q repoPinned=%v", w2.git.savedRepo, w2.git.repoPinned)
	}
}

func TestGitRepoForAutoFetch(t *testing.T) {
	t.Run("each open repo gets staggered delay increasing by index and stops on close", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		w.trust.ctx = context.Background()
		w.set.GitAutoFetch = true
		w.set.GitAutoFetchPeriod = 120

		ws := filepath.FromSlash("/ws")
		targets := []gitx.DiscoveredRepo{
			{Kind: gitx.RepoNested, Root: filepath.Join(ws, "r0"), Rel: "r0", Initialized: true},
			{Kind: gitx.RepoNested, Root: filepath.Join(ws, "r1"), Rel: "r1", Initialized: true},
			{Kind: gitx.RepoNested, Root: filepath.Join(ws, "r2"), Rel: "r2", Initialized: true},
		}
		rs0 := w.openRepoState(targets[0], &gitx.Repo{}, ws, targets[0].Root, ".", "r0")
		rs1 := w.openRepoState(targets[1], &gitx.Repo{}, ws, targets[1].Root, ".", "r1")
		rs2 := w.openRepoState(targets[2], &gitx.Repo{}, ws, targets[2].Root, ".", "r2")
		t.Cleanup(func() { w.closeAllRepos() })

		w.git.discovery = gitx.Discovery{Repos: targets}
		w.activateRepoState(rs0)

		w.syncGitAutoFetch()
		for i, rs := range []*repoState{rs0, rs1, rs2} {
			if rs.autoFetch == nil {
				t.Fatalf("repo %d has nil autoFetch", i)
			}
		}
		d0, d1, d2 := rs0.autoFetch.delay(), rs1.autoFetch.delay(), rs2.autoFetch.delay()
		if d0 != 0 || !(d0 < d1 && d1 < d2) {
			t.Fatalf("stagger delays = (%v, %v, %v); want 0 < d1 < d2", d0, d1, d2)
		}

		// Closing a repo stops and clears its autoFetch while leaving others intact.
		af1 := rs1.autoFetch
		w.closeRepoState(rs1)
		if rs1.autoFetch != nil {
			t.Fatal("closeRepoState did not clear rs1.autoFetch")
		}
		af1.mu.Lock()
		stopped := af1.fetcher == nil && af1.staggerTimer == nil && !af1.enabled
		af1.mu.Unlock()
		if !stopped {
			t.Fatal("closeRepoState did not stop rs1's autoFetch fetcher and stagger timer")
		}
		if rs0.autoFetch == nil || rs2.autoFetch == nil {
			t.Fatal("closing rs1 affected other repos' autoFetch")
		}
	})

	t.Run("at most 2 repositories fetch concurrently", func(t *testing.T) {
		var g gitState
		sem := g.autoFetchLimiter()
		if cap(sem) != maxConcurrentAutoFetches || maxConcurrentAutoFetches != 2 {
			t.Fatalf("autoFetchLimiter cap = %d; want 2", cap(sem))
		}

		var active atomic.Int32
		var peak atomic.Int32
		entered := make(chan int, 4)
		release := make(chan struct{})
		done := make(chan error, 4)

		var wg sync.WaitGroup
		for i := range 4 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				err := runLimitedAutoFetch(context.Background(), sem, func(ctx context.Context) error {
					cur := active.Add(1)
					for {
						prev := peak.Load()
						if cur <= prev || peak.CompareAndSwap(prev, cur) {
							break
						}
					}
					entered <- id
					<-release
					active.Add(-1)
					return nil
				})
				done <- err
			}(i)
		}

		// Exactly 2 workers enter the fetch body while the other 2 wait on sem.
		for range 2 {
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for first 2 fetches to start")
			}
		}
		// Give the other 2 goroutines a chance to run and verify none bypassed the semaphore.
		select {
		case id := <-entered:
			t.Fatalf("3rd fetch (%d) entered concurrently beyond max 2", id)
		case <-time.After(40 * time.Millisecond):
		}
		if got := active.Load(); got != 2 {
			t.Fatalf("active concurrent fetches = %d; want 2", got)
		}

		// Also verify a canceled waiter unblocks immediately while slots are full.
		cancelCtx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := runLimitedAutoFetch(cancelCtx, sem, func(context.Context) error {
			t.Fatal("canceled fetch should not execute")
			return nil
		}); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled waiter err = %v; want context.Canceled", err)
		}

		close(release)
		wg.Wait()
		close(done)
		for err := range done {
			if err != nil {
				t.Fatalf("limited fetch returned error: %v", err)
			}
		}
		if got := peak.Load(); got != 2 {
			t.Fatalf("peak concurrent fetches = %d; want 2", got)
		}
	})

	t.Run("non-active repo fetch failure logs to Git output without toast", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		ws := filepath.FromSlash("/ws")
		tA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: filepath.Join(ws, "repo-a"), Rel: "repo-a", Initialized: true}
		tB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: filepath.Join(ws, "repo-b"), Rel: "repo-b", Initialized: true}
		rsA := w.openRepoState(tA, &gitx.Repo{}, ws, tA.Root, ".", "repo-a")
		rsB := w.openRepoState(tB, &gitx.Repo{}, ws, tB.Root, ".", "repo-b")
		t.Cleanup(func() { w.closeAllRepos() })

		w.activateRepoState(rsA)
		rsA.autoFetch = &gitAutoFetchState{generation: 1}
		rsB.autoFetch = &gitAutoFetchState{generation: 1}

		w.handleAutoFetchResult(rsB, rsB.autoFetch, 1, gitx.ErrAuthRequired)
		if len(w.toasts) != 0 {
			t.Fatalf("non-active auto-fetch failure unexpectedly showed toasts: %+v", w.toasts)
		}
		gitLogs := w.output.lines(outputGit)
		if !slices.ContainsFunc(gitLogs, func(e outputLine) bool {
			return e.err && strings.Contains(e.text, "repo-b") && strings.Contains(e.text, "fetch")
		}) {
			t.Fatalf("expected repo-b fetch failure in outputGit, got %+v", gitLogs)
		}

		// Active repo failure keeps existing behavior (no toast, no extra duplicate repo-error log).
		beforeLogs := len(w.output.lines(outputGit))
		w.handleAutoFetchResult(rsA, rsA.autoFetch, 1, gitx.ErrAuthRequired)
		if len(w.toasts) != 0 {
			t.Fatalf("active auto-fetch failure unexpectedly showed toasts: %+v", w.toasts)
		}
		if len(w.output.lines(outputGit)) != beforeLogs {
			t.Fatalf("active auto-fetch logged unexpected extra output entries: %+v", w.output.lines(outputGit)[beforeLogs:])
		}
	})
}
