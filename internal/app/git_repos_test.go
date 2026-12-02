package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/workspace"
	"github.com/Licoy/huncrow/locales"
)

func TestGitRepoSelectionOrder(t *testing.T) {
	enclosing := gitx.DiscoveredRepo{
		Kind:        gitx.RepoEnclosing,
		Root:        filepath.FromSlash("/ws"),
		Rel:         ".",
		Initialized: true,
	}
	nestedA := gitx.DiscoveredRepo{
		Kind:        gitx.RepoNested,
		Root:        filepath.FromSlash("/ws/apps/a"),
		Rel:         "apps/a",
		Initialized: true,
	}
	nestedB := gitx.DiscoveredRepo{
		Kind:        gitx.RepoNested,
		Root:        filepath.FromSlash("/ws/apps/b"),
		Rel:         "apps/b",
		Initialized: true,
	}
	uninitSub := gitx.DiscoveredRepo{
		Kind:        gitx.RepoSubmodule,
		Root:        filepath.FromSlash("/ws/libs/uninit"),
		Rel:         "libs/uninit",
		Parent:      enclosing.Root,
		Initialized: false,
	}
	consentRepo := gitx.DiscoveredRepo{
		Kind:         gitx.RepoNested,
		Root:         filepath.FromSlash("/ws/ext"),
		Rel:          "ext",
		Initialized:  true,
		NeedsConsent: true,
	}

	t.Run("prefers saved session repo when eligible", func(t *testing.T) {
		got, ok := selectDiscoveredRepo([]gitx.DiscoveredRepo{enclosing, nestedA, nestedB}, "apps/b")
		if !ok || got.Rel != "apps/b" {
			t.Fatalf("selectDiscoveredRepo = (%+v, %v), want apps/b", got, ok)
		}
	})

	t.Run("skips uninitialized saved repo and falls back to enclosing", func(t *testing.T) {
		got, ok := selectDiscoveredRepo([]gitx.DiscoveredRepo{enclosing, uninitSub, nestedA}, "libs/uninit")
		if !ok || got.Rel != "." {
			t.Fatalf("selectDiscoveredRepo = (%+v, %v), want enclosing", got, ok)
		}
	})

	t.Run("skips needs-consent saved repo and falls back to enclosing", func(t *testing.T) {
		got, ok := selectDiscoveredRepo([]gitx.DiscoveredRepo{enclosing, consentRepo, nestedA}, "ext")
		if !ok || got.Rel != "." {
			t.Fatalf("selectDiscoveredRepo = (%+v, %v), want enclosing", got, ok)
		}
	})

	t.Run("prefers enclosing when saved repo is absent", func(t *testing.T) {
		got, ok := selectDiscoveredRepo([]gitx.DiscoveredRepo{nestedA, enclosing, nestedB}, "missing")
		if !ok || got.Rel != "." {
			t.Fatalf("selectDiscoveredRepo = (%+v, %v), want enclosing", got, ok)
		}
	})

	t.Run("picks first initialized non-consent repo when no enclosing repo", func(t *testing.T) {
		got, ok := selectDiscoveredRepo([]gitx.DiscoveredRepo{uninitSub, consentRepo, nestedA, nestedB}, "")
		if !ok || got.Rel != "apps/a" {
			t.Fatalf("selectDiscoveredRepo = (%+v, %v), want apps/a", got, ok)
		}
	})

	t.Run("returns none when only uninitialized or needs-consent repos exist", func(t *testing.T) {
		if got, ok := selectDiscoveredRepo([]gitx.DiscoveredRepo{uninitSub, consentRepo}, "ext"); ok {
			t.Fatalf("selectDiscoveredRepo = (%+v, true), want none", got)
		}
		if got, ok := selectDiscoveredRepo(nil, ""); ok {
			t.Fatalf("selectDiscoveredRepo(nil) = (%+v, true), want none", got)
		}
	})
}

func TestGitRepoPathRoundTrip(t *testing.T) {
	bin, err := gitx.Detect(os.Environ(), "")
	if err != nil {
		t.Skip(err)
	}
	initGit := func(dir string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(bin.Path, "init", "-q", dir).CombinedOutput(); err != nil {
			t.Fatalf("git init %s: %v\n%s", dir, err, out)
		}
	}

	t.Run("workspace inside enclosing repository", func(t *testing.T) {
		real := t.TempDir()
		initGit(real)
		ws := filepath.Join(real, "packages", "sub")
		if err := os.MkdirAll(ws, 0o755); err != nil {
			t.Fatal(err)
		}
		repo, err := bin.Open(ws)
		if err != nil {
			t.Fatal(err)
		}
		sub, err := repo.Rel(ws)
		if err != nil || sub != "packages/sub" {
			t.Fatalf("repo.Rel(ws) = %q, %v; want packages/sub", sub, err)
		}
		g := newTestGitState(&repoState{wsRoot: ws, real: repo.Root(), sub: sub, repoRel: ".", repo: repo})

		inWS := g.absPath("packages/sub/src/a.go")
		wantInWS := filepath.Join(ws, "src", "a.go")
		if inWS != wantInWS {
			t.Fatalf("absPath in ws = %q; want %q", inWS, wantInWS)
		}
		if rel, ok := g.relPath(inWS); !ok || rel != "packages/sub/src/a.go" {
			t.Fatalf("relPath(%q) = (%q, %v); want packages/sub/src/a.go", inWS, rel, ok)
		}

		aboveWS := g.absPath("top.go")
		wantAboveWS := filepath.Join(repo.Root(), "top.go")
		if aboveWS != wantAboveWS {
			t.Fatalf("absPath above ws = %q; want %q", aboveWS, wantAboveWS)
		}
		if rel, ok := g.relPath(aboveWS); !ok || rel != "top.go" {
			t.Fatalf("relPath(%q) = (%q, %v); want top.go", aboveWS, rel, ok)
		}

		if _, ok := g.relPath(filepath.Join(t.TempDir(), "other.go")); ok {
			t.Fatal("relPath outside repository should be false")
		}
	})

	t.Run("nested repository inside workspace", func(t *testing.T) {
		ws := t.TempDir()
		nestedDir := filepath.Join(ws, "apps", "web")
		initGit(nestedDir)
		repo, err := bin.Open(nestedDir)
		if err != nil {
			t.Fatal(err)
		}
		g := newTestGitState(&repoState{wsRoot: ws, real: repo.Root(), sub: ".", repoRel: "apps/web", repo: repo})

		abs := g.absPath("src/index.ts")
		wantAbs := filepath.Join(ws, "apps", "web", "src", "index.ts")
		if abs != wantAbs {
			t.Fatalf("absPath = %q; want %q", abs, wantAbs)
		}
		if rel, ok := g.relPath(abs); !ok || rel != "src/index.ts" {
			t.Fatalf("relPath(%q) = (%q, %v); want src/index.ts", abs, rel, ok)
		}
		if rel, ok := g.relPath(filepath.Join(repo.Root(), "src", "index.ts")); !ok || rel != "src/index.ts" {
			t.Fatalf("relPath(resolved) = (%q, %v); want src/index.ts", rel, ok)
		}
		if rel, ok := g.relPath(filepath.Join(ws, "apps", "web")); !ok || rel != "." {
			t.Fatalf("relPath(nested root) = (%q, %v); want .", rel, ok)
		}
		// Files elsewhere in the workspace must not map into the nested repo (gutter/blame isolation).
		for _, outside := range []string{
			filepath.Join(ws, "README.md"),
			filepath.Join(ws, "apps", "api", "main.go"),
			ws,
		} {
			if rel, ok := g.relPath(outside); ok {
				t.Errorf("relPath(%q) = (%q, true); want false", outside, rel)
			}
		}
	})

	t.Run("enclosing repo excludes files inside nested child repos", func(t *testing.T) {
		ws := t.TempDir()
		initGit(ws)
		nestedDir := filepath.Join(ws, "apps", "web")
		initGit(nestedDir)

		enclosingRepo, err := bin.Open(ws)
		if err != nil {
			t.Fatal(err)
		}
		nestedRepo, err := bin.Open(nestedDir)
		if err != nil {
			t.Fatal(err)
		}
		g := &gitState{
			repoState: &repoState{
				wsRoot:  ws,
				real:    enclosingRepo.Root(),
				sub:     ".",
				repoRel: ".",
				repo:    enclosingRepo,
			},
			discovery: gitx.Discovery{Repos: []gitx.DiscoveredRepo{
				{Kind: gitx.RepoEnclosing, Root: enclosingRepo.Root(), Rel: ".", Initialized: true},
				{Kind: gitx.RepoNested, Root: nestedRepo.Root(), Rel: "apps/web", Parent: enclosingRepo.Root(), Initialized: true},
			}},
		}
		if rel, ok := g.relPath(filepath.Join(ws, "main.go")); !ok || rel != "main.go" {
			t.Fatalf("relPath(enclosing file) = (%q, %v); want main.go", rel, ok)
		}
		if rel, ok := g.relPath(filepath.Join(ws, "apps", "web", "src", "a.ts")); ok {
			t.Fatalf("relPath(file in nested repo) = (%q, true); want false", rel)
		}
		if rel, ok := g.relPath(filepath.Join(nestedRepo.Root(), "src", "a.ts")); ok {
			t.Fatalf("relPath(resolved file in nested repo) = (%q, true); want false", rel)
		}
		// The nested directory itself still maps so submodule/gitlink entries resolve in parent.
		if rel, ok := g.relPath(filepath.Join(ws, "apps", "web")); !ok || rel != "apps/web" {
			t.Fatalf("relPath(nested root) = (%q, %v); want apps/web", rel, ok)
		}
	})
}

func TestGitRepoDirMarksBubbleToWorkspaceRoot(t *testing.T) {
	ws := filepath.FromSlash("/w/workspace")
	w := &Workbench{git: newTestGitState()}
	g := &w.git
	g.wsRoot = ws
	g.real = filepath.Join(ws, "apps", "web")
	g.sub = "."
	g.repoRel = "apps/web"
	g.status.Files = []gitx.FileStatus{
		{Path: "src/a.go", Index: 'M', Worktree: '.'},
		{Path: "src/b.go", Index: '?', Worktree: '?'},
		{Path: "pkg/c.go", Index: 'A', Worktree: '.'},
		{Path: "conflict.go", Index: 'U', Worktree: 'U', Conflict: true},
	}
	w.indexStatus()

	wantFile := filepath.Join(ws, "apps", "web", "src", "a.go")
	if m := g.marks[wantFile]; m.kind != markModified || m.letter != "M" {
		t.Fatalf("mark of %s = %+v; want modified M", wantFile, m)
	}
	// Marks must bubble from src -> apps/web -> apps, stopping before workspace root.
	wantDirs := map[string]markKind{
		filepath.Join(ws, "apps", "web", "src"): markModified,
		filepath.Join(ws, "apps", "web", "pkg"): markAdded,
		filepath.Join(ws, "apps", "web"):        markConflict,
		filepath.Join(ws, "apps"):               markConflict,
	}
	for dir, want := range wantDirs {
		if got := g.dirs[dir]; got != want {
			t.Errorf("dirs[%s] = %v; want %v", dir, got, want)
		}
	}
	if _, ok := g.dirs[ws]; ok {
		t.Errorf("workspace root %s must not receive a dir mark", ws)
	}
}

func TestGitRepoWorkspaceChangedFiltering(t *testing.T) {
	ws := filepath.FromSlash("/w/workspace")
	enclosing := gitx.DiscoveredRepo{
		Kind:        gitx.RepoEnclosing,
		Root:        ws,
		Rel:         ".",
		Initialized: true,
	}
	nested := gitx.DiscoveredRepo{
		Kind:        gitx.RepoNested,
		Root:        filepath.Join(ws, "apps", "web"),
		Rel:         "apps/web",
		Parent:      ws,
		Initialized: true,
	}
	submodule := gitx.DiscoveredRepo{
		Kind:        gitx.RepoSubmodule,
		Root:        filepath.Join(ws, "libs", "ui"),
		Rel:         "libs/ui",
		Parent:      ws,
		Initialized: true,
	}
	deepSub := gitx.DiscoveredRepo{
		Kind:        gitx.RepoSubmodule,
		Root:        filepath.Join(ws, "apps", "web", "vendor", "mod"),
		Rel:         "apps/web/vendor/mod",
		Parent:      nested.Root,
		Initialized: true,
	}
	disc := gitx.Discovery{Repos: []gitx.DiscoveredRepo{enclosing, nested, submodule, deepSub}}

	t.Run("enclosing active ignores nested and submodule changes", func(t *testing.T) {
		g := &gitState{
			repoState: &repoState{wsRoot: ws, real: ws, sub: ".", repoRel: "."},
			discovery: disc, activeRepo: enclosing, hasActiveRepo: true,
		}
		for _, tc := range []struct {
			name   string
			change workspace.Change
			want   bool
		}{
			{"file in enclosing", workspace.Change{Path: filepath.Join(ws, "main.go"), Op: workspace.Modified}, true},
			{"file in apps sibling dir", workspace.Change{Path: filepath.Join(ws, "apps", "web2", "a.go"), Op: workspace.Modified}, true},
			{"file in nested repo", workspace.Change{Path: filepath.Join(ws, "apps", "web", "a.go"), Op: workspace.Modified}, false},
			{"nested repo dir hint", workspace.Change{Path: filepath.Join(ws, "apps", "web"), Op: workspace.Hint, IsDir: true}, false},
			{"file in submodule", workspace.Change{Path: filepath.Join(ws, "libs", "ui", "btn.go"), Op: workspace.Modified}, false},
			{"file in enclosing .git", workspace.Change{Path: filepath.Join(ws, ".git", "index"), Op: workspace.Modified}, false},
			{"degraded watch", workspace.Change{Op: workspace.Degraded}, false},
		} {
			if got := g.changesAffectRepo([]workspace.Change{tc.change}); got != tc.want {
				t.Errorf("%s: changesAffectRepo = %v; want %v", tc.name, got, tc.want)
			}
		}
	})

	t.Run("nested repo active only refreshes on own changes", func(t *testing.T) {
		g := &gitState{
			repoState: &repoState{wsRoot: ws, real: nested.Root, sub: ".", repoRel: "apps/web"},
			discovery: disc, activeRepo: nested, hasActiveRepo: true,
		}
		for _, tc := range []struct {
			name   string
			change workspace.Change
			want   bool
		}{
			{"file in active nested repo", workspace.Change{Path: filepath.Join(ws, "apps", "web", "src", "a.ts"), Op: workspace.Modified}, true},
			{"file in active nested .git", workspace.Change{Path: filepath.Join(ws, "apps", "web", ".git", "index"), Op: workspace.Modified}, false},
			{"file in deeper child submodule", workspace.Change{Path: filepath.Join(ws, "apps", "web", "vendor", "mod", "x.go"), Op: workspace.Modified}, false},
			{"file in workspace root", workspace.Change{Path: filepath.Join(ws, "README.md"), Op: workspace.Modified}, false},
			{"file in sibling repo", workspace.Change{Path: filepath.Join(ws, "libs", "ui", "a.go"), Op: workspace.Modified}, false},
			{"hint on workspace root ancestor", workspace.Change{Path: ws, Op: workspace.Hint, IsDir: true}, true},
			{"hint on sibling dir", workspace.Change{Path: filepath.Join(ws, "libs"), Op: workspace.Hint, IsDir: true}, false},
		} {
			if got := g.changesAffectRepo([]workspace.Change{tc.change}); got != tc.want {
				t.Errorf("%s: changesAffectRepo = %v; want %v", tc.name, got, tc.want)
			}
		}
	})

	t.Run("discovery affected detection", func(t *testing.T) {
		if !changesAffectDiscovery(ws, []workspace.Change{{Path: filepath.Join(ws, "apps", "new", ".git"), Op: workspace.Created}}) {
			t.Error("creating nested .git should affect discovery")
		}
		if !changesAffectDiscovery(ws, []workspace.Change{{Path: filepath.Join(ws, ".gitmodules"), Op: workspace.Modified}}) {
			t.Error("modifying .gitmodules should affect discovery")
		}
		if !changesAffectDiscovery(ws, []workspace.Change{{OldPath: filepath.Join(ws, "old", ".git"), Path: filepath.Join(ws, "moved", "x"), Op: workspace.Renamed}}) {
			t.Error("renaming .git should affect discovery")
		}
		if changesAffectDiscovery(ws, []workspace.Change{{Path: filepath.Join(ws, "apps", "web", ".git", "config"), Op: workspace.Modified}}) {
			t.Error("modifying .git/config should not trigger discovery")
		}
		if changesAffectDiscovery(ws, []workspace.Change{{Path: filepath.Join(ws, "src", "main.go"), Op: workspace.Modified}}) {
			t.Error("modifying regular source file should not trigger discovery")
		}
	})
}

func TestGitRepoRediscoveryKeepsCurrent(t *testing.T) {
	enclosing := gitx.DiscoveredRepo{
		Kind:        gitx.RepoEnclosing,
		Root:        filepath.FromSlash("/ws"),
		Rel:         ".",
		Initialized: true,
		Identity:    gitx.WorkspaceIdentity{Workspace: gitx.DirectoryIdentity{Path: filepath.FromSlash("/ws"), File: [2]uint64{1, 1}}},
	}
	nestedA := gitx.DiscoveredRepo{
		Kind:        gitx.RepoNested,
		Root:        filepath.FromSlash("/ws/a"),
		Rel:         "a",
		Parent:      enclosing.Root,
		Initialized: true,
		Identity:    gitx.WorkspaceIdentity{Workspace: gitx.DirectoryIdentity{Path: filepath.FromSlash("/ws/a"), File: [2]uint64{1, 2}}},
	}
	nestedB := gitx.DiscoveredRepo{
		Kind:        gitx.RepoNested,
		Root:        filepath.FromSlash("/ws/b"),
		Rel:         "b",
		Parent:      enclosing.Root,
		Initialized: true,
		Identity:    gitx.WorkspaceIdentity{Workspace: gitx.DirectoryIdentity{Path: filepath.FromSlash("/ws/b"), File: [2]uint64{1, 3}}},
	}

	w := &Workbench{git: newTestGitState()}
	w.git.gen = 7
	w.git.repo = &gitx.Repo{}
	w.git.activeRepo = nestedA
	w.git.hasActiveRepo = true
	w.git.savedRepo = "." // Even if savedRepo differs, re-discovery must keep current active repo.

	// Re-discovery adds nestedB and keeps nestedA -> current repo must stay untouched.
	w.applyDiscovery(gitx.Discovery{Repos: []gitx.DiscoveredRepo{enclosing, nestedA, nestedB}})
	if w.git.gen != 7 {
		t.Fatalf("re-discovery closed/reopened current repo: gen = %d, want 7", w.git.gen)
	}
	if !w.git.hasActiveRepo || w.git.activeRepo.Rel != "a" {
		t.Fatalf("activeRepo = (%+v, %v), want a", w.git.activeRepo, w.git.hasActiveRepo)
	}
	if len(w.git.discovery.Repos) != 3 {
		t.Fatalf("discovery repos = %d, want 3", len(w.git.discovery.Repos))
	}

	// closeRepo must NOT clear discovery, savedRepo, or reposHintDismissed.
	w.git.reposHintDismissed = true
	w.closeRepo()
	if len(w.git.discovery.Repos) != 3 || w.git.savedRepo != "." || !w.git.reposHintDismissed {
		t.Fatalf("closeRepo cleared persistent discovery fields: repos=%d saved=%q dismissed=%v",
			len(w.git.discovery.Repos), w.git.savedRepo, w.git.reposHintDismissed)
	}

	// Re-discovery when current repo disappears falls back to gitNotRepo when no eligible repos remain.
	w.git.repo = &gitx.Repo{}
	w.git.activeRepo = nestedA
	w.git.hasActiveRepo = true
	w.applyDiscovery(gitx.Discovery{Repos: nil})
	if w.git.failure != gitNotRepo || w.git.hasActiveRepo {
		t.Fatalf("after all repos removed: failure=%v hasActive=%v, want gitNotRepo/false", w.git.failure, w.git.hasActiveRepo)
	}
}

func TestGitRepoSwitchBehaviorAndOrdering(t *testing.T) {
	enclosing := gitx.DiscoveredRepo{
		Kind:        gitx.RepoEnclosing,
		Root:        filepath.FromSlash("/ws"),
		Rel:         ".",
		Initialized: true,
	}
	nested := gitx.DiscoveredRepo{
		Kind:        gitx.RepoNested,
		Root:        filepath.FromSlash("/ws/app"),
		Rel:         "app",
		Parent:      enclosing.Root,
		Initialized: true,
	}
	sub := gitx.DiscoveredRepo{
		Kind:        gitx.RepoSubmodule,
		Root:        filepath.FromSlash("/ws/app/lib"),
		Rel:         "app/lib",
		Parent:      nested.Root,
		Name:        "lib",
		Initialized: true,
	}
	deepSub := gitx.DiscoveredRepo{
		Kind:        gitx.RepoSubmodule,
		Root:        filepath.FromSlash("/ws/app/lib/inner"),
		Rel:         "app/lib/inner",
		Parent:      sub.Root,
		Name:        "inner",
		Initialized: false,
	}
	rootSub := gitx.DiscoveredRepo{
		Kind:        gitx.RepoSubmodule,
		Root:        filepath.FromSlash("/ws/shared"),
		Rel:         "shared",
		Parent:      enclosing.Root,
		Name:        "shared",
		Initialized: false,
	}
	consent := gitx.DiscoveredRepo{
		Kind:         gitx.RepoNested,
		Root:         filepath.FromSlash("/ws/ext"),
		Rel:          "ext",
		Parent:       enclosing.Root,
		Initialized:  true,
		NeedsConsent: true,
		Identity: gitx.WorkspaceIdentity{
			Worktree: gitx.DirectoryIdentity{Path: filepath.FromSlash("/ws/ext")},
			GitDir:   gitx.DirectoryIdentity{Path: filepath.FromSlash("/outside/.git/worktrees/ext")},
		},
	}

	t.Run("submodules indented under parent", func(t *testing.T) {
		items := orderRepoPickerItems([]gitx.DiscoveredRepo{enclosing, nested, sub, deepSub, consent, rootSub}, "")
		type rowSpec struct {
			rel   string
			depth int
		}
		var got []rowSpec
		for _, it := range items {
			got = append(got, rowSpec{it.repo.Rel, it.depth})
		}
		want := []rowSpec{
			{".", 0},
			{"shared", 1},
			{"app", 0},
			{"app/lib", 1},
			{"app/lib/inner", 2},
			{"ext", 0},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("ordered items = %+v; want %+v", got, want)
		}
		// Filtering for a submodule whose parent doesn't match resets its indent to 0.
		filtered := orderRepoPickerItems([]gitx.DiscoveredRepo{enclosing, nested, sub, deepSub}, "inner")
		if len(filtered) != 1 || filtered[0].repo.Rel != "app/lib/inner" || filtered[0].depth != 0 {
			t.Fatalf("filtered items = %+v; want single depth-0 inner", filtered)
		}
	})

	t.Run("resetRepoGitLogFilters clears repo-specific filters only", func(t *testing.T) {
		st := session.GitLog{
			Refs:        []string{"refs/heads/main"},
			Head:        true,
			Paths:       []string{"src/a.go"},
			Follow:      true,
			Authors:     []string{"<dev@example.com>"},
			Text:        "fix",
			Regex:       true,
			MatchCase:   true,
			Date:        "custom",
			Since:       "2026-01-01",
			Until:       "2026-12-31",
			FileTree:    true,
			BranchRatio: 25,
			DetailRatio: 60,
		}
		resetRepoGitLogFilters(&st)
		if len(st.Refs) != 0 || st.Head || len(st.Paths) != 0 || st.Follow {
			t.Fatalf("repo-specific filters not cleared: %+v", st)
		}
		if !slices.Equal(st.Authors, []string{"<dev@example.com>"}) || st.Text != "fix" || !st.Regex || !st.MatchCase ||
			st.Date != "custom" || st.Since != "2026-01-01" || st.Until != "2026-12-31" ||
			!st.FileTree || st.BranchRatio != 25 || st.DetailRatio != 60 {
			t.Fatalf("shared filters were modified: %+v", st)
		}
	})

	t.Run("uninitialized submodule switches to parent with toast", func(t *testing.T) {
		w := &Workbench{git: newTestGitState()}
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{enclosing, nested, rootSub}}
		w.git.activeRepo = nested
		w.git.hasActiveRepo = true
		w.git.repo = &gitx.Repo{}

		w.chooseRepoEntry(rootSub)
		if w.git.savedRepo != "." {
			t.Fatalf("savedRepo = %q; want parent '.'", w.git.savedRepo)
		}
		if len(w.toasts) != 1 || w.toasts[0].Title != locales.GitRepoSubmoduleInitFirst() {
			t.Fatalf("toasts = %+v; want %q", w.toasts, locales.GitRepoSubmoduleInitFirst())
		}
	})

	t.Run("needs-consent repo prompts with normal confirm button before switching", func(t *testing.T) {
		w := &Workbench{git: newTestGitState()}
		w.trust.ctx = context.Background()
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{enclosing, consent}}
		w.git.activeRepo = enclosing
		w.git.hasActiveRepo = true
		w.git.repo = &gitx.Repo{}

		w.chooseRepoEntry(consent)
		if w.git.savedRepo != "" {
			t.Fatalf("switched before consent: savedRepo = %q", w.git.savedRepo)
		}
		if w.ask == nil || !w.ask.open || !w.ask.normal || w.ask.danger {
			t.Fatalf("ask dialog = %+v; want open=true normal=true danger=false", w.ask)
		}
		if !strings.Contains(w.ask.body, consent.Identity.GitDir.Path) {
			t.Fatalf("consent body missing GitDir path: %q", w.ask.body)
		}
		w.ask.do()
		if w.git.savedRepo != "ext" {
			t.Fatalf("after confirm savedRepo = %q; want ext", w.git.savedRepo)
		}
	})

	t.Run("hint visibility, branch label, and command registration", func(t *testing.T) {
		w := New(Options{})
		t.Cleanup(w.shutdown)

		// Single repo: hint hidden and branch label unchanged.
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{enclosing}}
		w.git.activeRepo = enclosing
		w.git.hasActiveRepo = true
		if w.git.showReposHint() {
			t.Fatal("single repo must not show multi-repo hint")
		}
		if got := w.repoBranchEntryLabel("main"); got != "main" {
			t.Fatalf("single repo branch label = %q; want main", got)
		}

		// Multiple repos with enclosing active: hint visible and branch label shows repo · branch.
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{enclosing, nested}}
		if !w.git.showReposHint() {
			t.Fatal("enclosing active with nested repo should show hint")
		}
		if got, want := w.repoBranchEntryLabel("main"), locales.GitRepoBranchLabel("ws", "main"); got != want {
			t.Fatalf("multi-repo branch label = %q; want %q", got, want)
		}
		w.git.reposHintDismissed = true
		if w.git.showReposHint() {
			t.Fatal("dismissed hint must stay hidden")
		}
		w.git.reposHintDismissed = false
		w.git.activeRepo = nested
		if w.git.showReposHint() {
			t.Fatal("non-enclosing active repo must not show enclosing hint")
		}

		// Command registered in action table and omnibar without a default shortcut.
		if !w.shortcut(actionGitSwitchRepo).IsZero() {
			t.Fatalf("git.switchRepo must not have a default shortcut: %+v", w.shortcut(actionGitSwitchRepo))
		}
		wantCmdName := gitActionLabel(locales.GitSwitchRepoEllipsis())
		if got := actionName(actionGitSwitchRepo); got != wantCmdName {
			t.Fatalf("actionName = %q; want %q", got, wantCmdName)
		}
		cmds := w.omniCommands()
		if !slices.ContainsFunc(cmds, func(c omniCommand) bool {
			return c.action == actionGitSwitchRepo && c.name == wantCmdName
		}) {
			t.Fatalf("omniCommands missing %q", wantCmdName)
		}
	})
}
