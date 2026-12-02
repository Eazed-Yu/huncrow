package gitx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"testing"
)

func TestDiscoverEnclosing(t *testing.T) {
	repo := newTestRepo(t)
	child := filepath.Join(repo.Root(), "child")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{repo.Root(), child} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			trusted := discoverTestIdentity(t, path)
			got := discoverTestRun(t, repo.git, trusted, DiscoverOptions{})
			want := DiscoveredRepo{
				Kind: RepoEnclosing, Root: trusted.Worktree.Path, Rel: ".",
				Initialized: true, Identity: trusted,
			}
			assertDiscovery(t, got, Discovery{Repos: []DiscoveredRepo{want}})
		})
	}
}

func TestDiscoverNestedDepth(t *testing.T) {
	git := newTestGit(t)
	trusted := discoverTestIdentity(t, t.TempDir())
	parent := filepath.Join(trusted.Workspace.Path, "first")
	child := filepath.Join(parent, "second")
	for _, path := range []string{parent, child} {
		if err := git.Init(path); err != nil {
			t.Fatal(err)
		}
	}
	nested := []DiscoveredRepo{
		{Kind: RepoNested, Root: parent, Rel: "first", Initialized: true, Identity: discoverTestIdentity(t, parent)},
		{Kind: RepoNested, Root: child, Rel: "first/second", Parent: parent, Initialized: true, Identity: discoverTestIdentity(t, child)},
	}
	for _, tc := range []struct{ depth, count int }{{0, 0}, {1, 1}, {2, 2}, {-1, 2}} {
		t.Run(strconv.Itoa(tc.depth), func(t *testing.T) {
			got := discoverTestRun(t, git, trusted, DiscoverOptions{MaxDepth: tc.depth})
			assertDiscovery(t, got, Discovery{Repos: nested[:tc.count]})
			if tc.depth != 2 {
				return
			}
			for _, found := range got.Repos {
				if err := found.Identity.Validate(); err != nil {
					t.Errorf("Validate %q: %v", found.Rel, err)
				}
				opened, err := git.OpenTrusted(t.Context(), found.Identity)
				if err != nil || opened.Root() != found.Root {
					t.Errorf("OpenTrusted %q = %v, %v", found.Rel, opened, err)
				}
			}
		})
	}
}

func TestDiscoverSubmodules(t *testing.T) {
	source := newTestRepo(t)
	repoGit(t, source, "commit", "--allow-empty", "-m", "initial")
	remote := filepath.Join(t.TempDir(), "module.git")
	repoGit(t, source, "clone", "--bare", ".", remote)
	parent := newTestRepo(t)
	add := func(repo *Repo, name, path string) {
		t.Helper()
		repoGit(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "--name", name, "--", remote, path)
	}
	add(parent, "init.one", "scope/initialized")
	add(parent, "uninit", "scope/uninitialized")
	add(parent, "outside", "scope-other")
	repoGit(t, parent, "submodule", "deinit", "-f", "--", "scope/uninitialized")
	uninitialized := filepath.Join(parent.Root(), "scope", "uninitialized")
	if err := os.RemoveAll(uninitialized); err != nil {
		t.Fatal(err)
	}
	sub, err := parent.git.Open(filepath.Join(parent.Root(), "scope", "initialized"))
	if err != nil {
		t.Fatal(err)
	}
	add(sub, "deep", "more/deep")
	repoGit(t, parent, "config", "--file", ".gitmodules", "include.path", "included.config")
	putGitFile(t, parent, "included.config", "[invalid\n")
	putGitFile(t, parent, ".git/config", "[invalid\n")

	trusted := discoverTestIdentity(t, filepath.Join(parent.Root(), "scope"))
	first := discoverTestIdentity(t, sub.Root())
	deep := discoverTestIdentity(t, filepath.Join(first.Worktree.Path, "more", "deep"))
	enclosing := DiscoveredRepo{
		Kind: RepoEnclosing, Root: trusted.Worktree.Path, Rel: ".", Initialized: true, Identity: trusted,
	}
	got := discoverTestRun(t, parent.git, trusted, DiscoverOptions{MaxDepth: 1, Submodules: true})
	assertDiscovery(t, got, Discovery{Repos: []DiscoveredRepo{
		enclosing,
		{Kind: RepoSubmodule, Root: first.Worktree.Path, Rel: "initialized", Parent: enclosing.Root, Name: "init.one", Initialized: true, Identity: first},
		{Kind: RepoSubmodule, Root: deep.Worktree.Path, Rel: "initialized/more/deep", Parent: first.Worktree.Path, Name: "deep", Initialized: true, Identity: deep},
		{Kind: RepoSubmodule, Root: filepath.Join(trusted.Workspace.Path, "uninitialized"), Rel: "uninitialized", Parent: enclosing.Root, Name: "uninit"},
	}})
}

func TestDiscoverRejectsInvalidSubmodulePaths(t *testing.T) {
	git := newTestGit(t)
	trusted := discoverTestIdentity(t, t.TempDir())
	path := filepath.Join(trusted.Workspace.Path, "parent")
	if err := git.Init(path); err != nil {
		t.Fatal(err)
	}
	parent, err := git.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"escape", "absolute"} {
		if err := os.Mkdir(filepath.Join(trusted.Workspace.Path, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	repoGit(t, parent, "config", "--file", ".gitmodules", "submodule.escape.path", "../escape")
	repoGit(t, parent, "config", "--file", ".gitmodules", "submodule.absolute.path", filepath.ToSlash(filepath.Join(trusted.Workspace.Path, "absolute")))
	got := discoverTestRun(t, git, trusted, DiscoverOptions{MaxDepth: 1, Submodules: true})
	assertDiscovery(t, got, Discovery{Repos: []DiscoveredRepo{
		{Kind: RepoNested, Root: path, Rel: "parent", Initialized: true, Identity: discoverTestIdentity(t, path)},
	}})
}

func TestDiscoverSkipsIgnoredDirectories(t *testing.T) {
	git := newTestGit(t)
	trusted := discoverTestIdentity(t, t.TempDir())
	root := trusted.Workspace.Path
	for _, rel := range []string{"kept", "kept/.git/hidden", "group/relative/deeper", "absolute", "node_modules/dependency"} {
		if err := git.Init(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
	}
	got := discoverTestRun(t, git, trusted, DiscoverOptions{
		MaxDepth: -1,
		Ignored:  []string{"group/relative", filepath.Join(root, "absolute")},
	})
	path := filepath.Join(root, "kept")
	assertDiscovery(t, got, Discovery{Repos: []DiscoveredRepo{
		{Kind: RepoNested, Root: path, Rel: "kept", Initialized: true, Identity: discoverTestIdentity(t, path)},
	}})
}

func TestDiscoverSkipsSymlinkDirectories(t *testing.T) {
	repo := newTestRepo(t)
	trusted := discoverTestIdentity(t, repo.Root())
	target := filepath.Join(trusted.Workspace.Path, "deeper", "repo")
	if err := repo.git.Init(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(trusted.Workspace.Path, "link")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
	repoGit(t, repo, "config", "--file", ".gitmodules", "submodule.link.path", "link")
	repoGit(t, repo, "config", "--file", ".gitmodules", "submodule.missing.path", "link/uninitialized")
	got := discoverTestRun(t, repo.git, trusted, DiscoverOptions{MaxDepth: 1, Submodules: true})
	assertDiscovery(t, got, Discovery{Repos: []DiscoveredRepo{
		{Kind: RepoEnclosing, Root: trusted.Worktree.Path, Rel: ".", Initialized: true, Identity: trusted},
	}})
}

func TestDiscoverLinkedWorktreeConsent(t *testing.T) {
	main := newTestRepo(t)
	other := newTestRepo(t)
	repoGit(t, main, "commit", "--allow-empty", "-m", "initial")
	repoGit(t, other, "commit", "--allow-empty", "-m", "initial")
	workspace := filepath.Join(t.TempDir(), "workspace")
	repoGit(t, main, "worktree", "add", "-b", "workspace", workspace)
	trusted := discoverTestIdentity(t, workspace)
	external := filepath.Join(trusted.Workspace.Path, "external")
	same := filepath.Join(trusted.Workspace.Path, "same")
	repoGit(t, other, "worktree", "add", "-b", "external", external)
	repoGit(t, main, "worktree", "add", "-b", "same", same)

	got := discoverTestRun(t, main.git, trusted, DiscoverOptions{MaxDepth: 1})
	assertDiscovery(t, got, Discovery{Repos: []DiscoveredRepo{
		{Kind: RepoEnclosing, Root: trusted.Worktree.Path, Rel: ".", Initialized: true, Identity: trusted},
		{Kind: RepoNested, Root: external, Rel: "external", Parent: trusted.Worktree.Path, Initialized: true, NeedsConsent: true, Identity: discoverTestIdentity(t, external)},
		{Kind: RepoNested, Root: same, Rel: "same", Parent: trusted.Worktree.Path, Initialized: true, Identity: discoverTestIdentity(t, same)},
	}})
}

func TestDiscoverLimitNaturalOrder(t *testing.T) {
	repo := newTestRepo(t)
	trusted := discoverTestIdentity(t, repo.Root())
	second := filepath.Join(trusted.Worktree.Path, "repo2")
	tenth := filepath.Join(trusted.Worktree.Path, "repo10")
	for _, path := range []string{tenth, second} {
		if err := repo.git.Init(path); err != nil {
			t.Fatal(err)
		}
	}
	enclosing := DiscoveredRepo{
		Kind: RepoEnclosing, Root: trusted.Worktree.Path, Rel: ".", Initialized: true, Identity: trusted,
	}
	sorted := []DiscoveredRepo{
		enclosing,
		{Kind: RepoNested, Root: second, Rel: "repo2", Parent: enclosing.Root, Initialized: true, Identity: discoverTestIdentity(t, second)},
		{Kind: RepoNested, Root: tenth, Rel: "repo10", Parent: enclosing.Root, Initialized: true, Identity: discoverTestIdentity(t, tenth)},
	}
	got := discoverTestRun(t, repo.git, trusted, DiscoverOptions{MaxDepth: 1, Limit: 2})
	assertDiscovery(t, got, Discovery{Repos: sorted[:2], Truncated: true})
	got = discoverTestRun(t, repo.git, trusted, DiscoverOptions{MaxDepth: 1, Limit: 3})
	assertDiscovery(t, got, Discovery{Repos: sorted})
}

func TestDiscoverWorkspaceChangedAndCancelled(t *testing.T) {
	git := newTestGit(t)
	path := filepath.Join(t.TempDir(), "workspace")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	trusted := discoverTestIdentity(t, path)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := git.DiscoverRepositories(ctx, trusted, DiscoverOptions{}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled discovery = %v, want context.Canceled", err)
	}
	if err := os.Rename(path, path+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := git.DiscoverRepositories(t.Context(), trusted, DiscoverOptions{}); !errors.Is(err, ErrWorkspaceChanged) {
		t.Errorf("discovery after workspace replacement = %v, want ErrWorkspaceChanged", err)
	}
}

func TestDiscoveryAffected(t *testing.T) {
	for _, tc := range []struct {
		rel  string
		want bool
	}{
		{".git", true},
		{".gitmodules", true},
		{"src/vendor/.git", true},
		{"src/vendor/.gitmodules", true},
		{"", false},
		{"src/.git/config", false},
		{"src/.gitmodules.bak", false},
		{"src/project.git", false},
	} {
		if got := DiscoveryAffected(tc.rel); got != tc.want {
			t.Errorf("DiscoveryAffected(%q) = %t, want %t", tc.rel, got, tc.want)
		}
	}
}

func discoverTestIdentity(t *testing.T, path string) WorkspaceIdentity {
	t.Helper()
	id, err := InspectWorkspace(path)
	if err != nil {
		t.Fatalf("InspectWorkspace(%q): %v", path, err)
	}
	return id
}

func discoverTestRun(t *testing.T, git Git, trusted WorkspaceIdentity, opts DiscoverOptions) Discovery {
	t.Helper()
	got, err := git.DiscoverRepositories(t.Context(), trusted, opts)
	if err != nil {
		t.Fatalf("DiscoverRepositories(%+v): %v", opts, err)
	}
	return got
}

func assertDiscovery(t *testing.T, got, want Discovery) {
	t.Helper()
	if got.Truncated != want.Truncated || !slices.Equal(got.Repos, want.Repos) {
		t.Fatalf("DiscoverRepositories = %+v, want %+v", got, want)
	}
}
