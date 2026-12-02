package gitx

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func newSubmoduleTestRepo(t *testing.T) (*Repo, string) {
	t.Helper()
	parent, child := newSubmoduleTestParent(t), newTestRepo(t)
	for _, content := range []string{"first\n", "second\n"} {
		putGitFile(t, child, "tracked.txt", content)
		repoGit(t, child, "add", "--", "tracked.txt")
		repoGit(t, child, "commit", "-m", strings.TrimSpace(content))
	}
	return parent, bareSubmoduleTestRemote(t, child)
}

func newSubmoduleTestParent(t *testing.T) *Repo {
	t.Helper()
	repo := newTestRepo(t)
	repo.git.Env = append(repo.git.Env,
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=protocol.file.allow", "GIT_CONFIG_VALUE_0=always")
	return repo
}

func bareSubmoduleTestRemote(t *testing.T, repo *Repo) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "remote.git")
	repoGit(t, repo, "clone", "--bare", "--", ".", bare)
	return (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(bare), "/")}).String()
}

func cloneSubmoduleTestRepo(t *testing.T, repo *Repo) *Repo {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "clone")
	repoGit(t, repo, "clone", "--no-recurse-submodules", "--", ".", clone)
	cloned, err := repo.git.Open(clone)
	if err != nil {
		t.Fatal(err)
	}
	return cloned
}

func submoduleTestCommit(t *testing.T, repo *Repo, path, ref string) string {
	t.Helper()
	return strings.TrimSpace(string(repoGit(t, repo, "-C", path, "rev-parse", ref)))
}

func TestSubmodulesWithoutGitmodules(t *testing.T) {
	repo := newTestRepo(t)
	got, err := repo.Submodules(t.Context())
	if err != nil || got != nil {
		t.Fatalf("Submodules = %+v, %v, want nil, nil", got, err)
	}
}

func TestSubmodulesWorktreeStates(t *testing.T) {
	repo, remoteURL := newSubmoduleTestRepo(t)
	const current = "a 中文 module"
	for _, item := range []struct{ name, path string }{
		{"waiting", "z uninitialized"},
		{"older", "b older"},
		{"current.name", current},
	} {
		repoGit(t, repo, "submodule", "add", "--name", item.name, "--", remoteURL, item.path)
	}
	repoGit(t, repo, "commit", "-m", "add submodules")
	latest := submoduleTestCommit(t, repo, current, "HEAD")
	older := submoduleTestCommit(t, repo, current, "HEAD^")
	repoGit(t, repo, "-C", "b older", "checkout", "--detach", older)
	repoGit(t, repo, "submodule", "deinit", "--", "z uninitialized")
	id, err := InspectWorkspace(repo.Root())
	if err != nil {
		t.Fatal(err)
	}
	trusted, err := repo.git.OpenTrusted(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	want := []Submodule{
		{Name: "current.name", Path: current, URL: remoteURL, Recorded: latest, Checked: latest, Status: SubmoduleCurrent},
		{Name: "older", Path: "b older", URL: remoteURL, Recorded: latest, Checked: older, Status: SubmoduleOutOfDate},
		{Name: "waiting", Path: "z uninitialized", URL: remoteURL, Recorded: latest, Status: SubmoduleUninitialized},
	}
	got, err := trusted.Submodules(t.Context())
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("Submodules = %+v, %v, want %+v", got, err, want)
	}
}

func TestSubmodulesIndexEntries(t *testing.T) {
	repo, remoteURL := newSubmoduleTestRepo(t)
	repoGit(t, repo, "submodule", "add", "--", remoteURL, "conflicted")
	latest := submoduleTestCommit(t, repo, "conflicted", "HEAD")
	older := submoduleTestCommit(t, repo, "conflicted", "HEAD^")
	repoGit(t, repo, "config", "--file", ".gitmodules", "submodule.orphan.path", "orphan")
	repoGit(t, repo, "config", "--file", ".gitmodules", "submodule.orphan.url", remoteURL)
	repoGit(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+latest+",unregistered")
	repoGit(t, repo, "update-index", "--force-remove", "--", "conflicted")
	stages := fmt.Sprintf("160000 %s 1\tconflicted\n160000 %s 2\tconflicted\n", older, latest)
	if _, err := repo.runWith(t.Context(), commandOptions{stdin: strings.NewReader(stages)}, "update-index", "--index-info"); err != nil {
		t.Fatal(err)
	}
	want := []Submodule{
		{Name: "conflicted", Path: "conflicted", URL: remoteURL, Checked: latest, Status: SubmoduleConflict},
		{Path: "unregistered", Recorded: latest, Status: SubmoduleUninitialized},
	}
	got, err := repo.Submodules(t.Context())
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("Submodules = %+v, %v, want %+v", got, err, want)
	}
}

func TestSubmoduleUpdatePaths(t *testing.T) {
	repo, remoteURL := newSubmoduleTestRepo(t)
	const selected, sibling = "mod[1]", "mod1"
	for _, path := range []string{selected, sibling} {
		repoGit(t, repo, "submodule", "add", "--", remoteURL, path)
	}
	repoGit(t, repo, "commit", "-m", "add submodules")
	repo = cloneSubmoduleTestRepo(t, repo)
	var progress []string
	o := SubmoduleUpdateOptions{Init: true, Paths: []string{selected}}
	if err := repo.SubmoduleUpdate(t.Context(), o, func(line string) { progress = append(progress, line) }); err != nil {
		t.Fatal(err)
	}
	if len(progress) == 0 {
		t.Error("SubmoduleUpdate did not report progress")
	}
	if content, err := os.ReadFile(filepath.Join(repo.Root(), selected, "tracked.txt")); err != nil || string(content) != "second\n" {
		t.Fatalf("selected checkout = %q, %v", content, err)
	}
	if _, err := os.Stat(filepath.Join(repo.Root(), sibling, "tracked.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("unselected checkout: %v, want missing file", err)
	}
	latest := submoduleTestCommit(t, repo, selected, "HEAD")
	repoGit(t, repo, "-C", selected, "checkout", "--detach", "HEAD^")
	o.Init = false
	if err := repo.SubmoduleUpdate(t.Context(), o, nil); err != nil {
		t.Fatal(err)
	}
	if got := submoduleTestCommit(t, repo, selected, "HEAD"); got != latest {
		t.Fatalf("updated submodule HEAD = %s, want %s", got, latest)
	}
}

func TestSubmoduleUpdateActiveGlob(t *testing.T) {
	repo, remoteURL := newSubmoduleTestRepo(t)
	for _, path := range []string{"active-one", "inactive"} {
		repoGit(t, repo, "submodule", "add", "--", remoteURL, path)
	}
	repoGit(t, repo, "commit", "-m", "add submodules")
	repo = cloneSubmoduleTestRepo(t, repo)
	repoGit(t, repo, "config", "submodule.active", ":(glob)active-*")
	if err := repo.SubmoduleUpdate(t.Context(), SubmoduleUpdateOptions{Init: true}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo.Root(), "active-one", "tracked.txt")); err != nil {
		t.Fatalf("active checkout: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo.Root(), "inactive", "tracked.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("inactive checkout: %v, want missing file", err)
	}
}

func TestSubmoduleUpdateBackslashPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("backslash is a path separator on Windows")
	}
	repo, remoteURL := newSubmoduleTestRepo(t)
	const path = `mod\ule`
	repoGit(t, repo, "submodule", "add", "--name", "named", "--", remoteURL, path)
	repoGit(t, repo, "commit", "-m", "add submodule")
	repo = cloneSubmoduleTestRepo(t, repo)
	if err := repo.SubmoduleUpdate(t.Context(), SubmoduleUpdateOptions{Init: true, Paths: []string{path}}, nil); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(filepath.Join(repo.Root(), path, "tracked.txt")); err != nil || string(content) != "second\n" {
		t.Fatalf("submodule checkout = %q, %v", content, err)
	}
}

func TestSubmoduleUpdateRecursive(t *testing.T) {
	middle, leafURL := newSubmoduleTestRepo(t)
	repoGit(t, middle, "submodule", "add", "--", leafURL, "leaf")
	repoGit(t, middle, "commit", "-m", "add nested submodule")
	repo := newSubmoduleTestParent(t)
	repoGit(t, repo, "submodule", "add", "--", bareSubmoduleTestRemote(t, middle), "middle")
	repoGit(t, repo, "commit", "-m", "add outer submodule")
	repo = cloneSubmoduleTestRepo(t, repo)
	if err := repo.SubmoduleUpdate(t.Context(), SubmoduleUpdateOptions{Init: true, Recursive: true}, nil); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(filepath.Join(repo.Root(), "middle", "leaf", "tracked.txt")); err != nil || string(content) != "second\n" {
		t.Fatalf("nested checkout = %q, %v", content, err)
	}
	got, err := repo.Submodules(t.Context())
	if err != nil || len(got) != 1 || got[0].Path != "middle" || got[0].Status != SubmoduleCurrent {
		t.Fatalf("Submodules after recursive checkout = %+v, %v, want direct submodule only", got, err)
	}
}

func TestSubmoduleSync(t *testing.T) {
	repo, remoteURL := newSubmoduleTestRepo(t)
	repoGit(t, repo, "submodule", "add", "--name", "saved.name", "--", remoteURL, "a 中文 module")
	const updatedURL = "https://example.invalid/moved.git"
	repoGit(t, repo, "config", "--file", ".gitmodules", "submodule.saved.name.url", updatedURL)
	if err := repo.SubmoduleSync(t.Context(), []string{"a 中文 module"}, false); err != nil {
		t.Fatal(err)
	}
	if got := string(repoGit(t, repo, "config", "--local", "--get", "submodule.saved.name.url")); got != updatedURL+"\n" {
		t.Errorf("parent submodule URL = %q, want %q", strings.TrimSpace(got), updatedURL)
	}
	if got := string(repoGit(t, repo, "-C", "a 中文 module", "config", "--local", "--get", "remote.origin.url")); got != updatedURL+"\n" {
		t.Errorf("child remote URL = %q, want %q", strings.TrimSpace(got), updatedURL)
	}
}

func TestSubmoduleInvalidPathsNeverRunsGit(t *testing.T) {
	repo := newTestRepo(t)
	trace := filepath.Join(t.TempDir(), "git.trace")
	repo.git.Env = append(repo.git.Env, "GIT_TRACE="+filepath.ToSlash(trace))
	for _, path := range []string{"/absolute", "C:/absolute", "../escape", "nested/../escape", "-flag", "nul\x00path", ""} {
		o := SubmoduleUpdateOptions{Paths: []string{"valid/path", path}}
		if err := repo.SubmoduleUpdate(t.Context(), o, nil); err == nil {
			t.Errorf("SubmoduleUpdate accepted %q", path)
		}
		if err := repo.SubmoduleSync(t.Context(), o.Paths, true); err == nil {
			t.Errorf("SubmoduleSync accepted %q", path)
		}
		if got := repo.SubmoduleUpdateCommandLine(o); got != nil {
			t.Errorf("SubmoduleUpdateCommandLine accepted %q: %q", path, got)
		}
	}
	if _, err := os.Stat(trace); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("invalid paths ran Git: stat trace returned %v", err)
	}
	repoGit(t, repo, "rev-parse", "--show-toplevel")
	if data, err := os.ReadFile(trace); err != nil || len(data) == 0 {
		t.Fatalf("Git trace fixture did not record rev-parse: %q, %v", data, err)
	}
}

func TestSubmoduleUpdateCommandLine(t *testing.T) {
	repo := &Repo{}
	for _, tt := range []struct {
		options SubmoduleUpdateOptions
		want    []string
	}{
		{want: []string{"git", "submodule", "update", "--"}},
		{options: SubmoduleUpdateOptions{Init: true, Recursive: true, Paths: []string{"a 中文 module", "second"}},
			want: []string{"git", "submodule", "update", "--init", "--recursive", "--", "a 中文 module", "second"}},
		{options: SubmoduleUpdateOptions{Paths: []string{"mod[1]"}},
			want: []string{"git", "submodule", "update", "--", ":(top,literal)mod[1]"}},
	} {
		if got := repo.SubmoduleUpdateCommandLine(tt.options); !slices.Equal(got, tt.want) {
			t.Errorf("SubmoduleUpdateCommandLine(%+v) = %q, want %q", tt.options, got, tt.want)
		}
	}
}

func TestSubmoduleUpdateCancellation(t *testing.T) {
	ctx, timeout := context.WithTimeout(t.Context(), 3*time.Second)
	defer timeout()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dir := t.TempDir()
	repo := &Repo{git: gitTestHelper(t, "wait"), root: dir, commonDir: dir}
	err := repo.SubmoduleUpdate(ctx, SubmoduleUpdateOptions{}, func(line string) {
		if line == "ready" {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SubmoduleUpdate after cancellation = %v, want context.Canceled", err)
	}
}

func TestSubmoduleUpdateAuthRequired(t *testing.T) {
	git := gitTestHelper(t, "error", "HUNCROW_GITX_TEST_ERROR=fatal: Authentication failed for 'https://example.invalid/module.git'")
	dir := t.TempDir()
	repo := &Repo{git: git, root: dir, commonDir: dir}
	if err := repo.SubmoduleUpdate(t.Context(), SubmoduleUpdateOptions{Init: true}, nil); !errors.Is(err, ErrAuthRequired) {
		t.Fatalf("SubmoduleUpdate authentication error = %v, want ErrAuthRequired", err)
	}
}
