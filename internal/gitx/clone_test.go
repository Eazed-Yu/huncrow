package gitx

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestCloneLocal(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	repoGit(t, repo, "commit", "--allow-empty", "-m", "initial")
	repoGit(t, repo, "switch", "-c", "release")
	putGitFile(t, repo, "release.txt", "release content")
	const symlinkTarget = "../outside"
	if runtime.GOOS != "windows" {
		if err := os.Symlink(symlinkTarget, filepath.Join(repo.Root(), "link")); err != nil {
			t.Fatal(err)
		}
	}
	repoGit(t, repo, "add", "--all")
	repoGit(t, repo, "commit", "-m", "release")
	target := filepath.Join(t.TempDir(), "empty target")
	if err := os.Mkdir(target, 0o750); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	var progress []string
	if err := repo.git.Clone(ctx, repo.Root(), target, CloneOptions{Branch: "release", Depth: 1},
		func(line string) { progress = append(progress, line) }); err != nil {
		t.Fatal(err)
	}
	if len(progress) == 0 {
		t.Fatal("missing clone progress")
	}
	cloned, err := repo.git.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		args []string
		want string
	}{
		{[]string{"symbolic-ref", "--short", "HEAD"}, "release"},
		{[]string{"rev-parse", "--is-shallow-repository"}, "true"},
		{[]string{"rev-list", "--count", "HEAD"}, "1"},
	} {
		if got := strings.TrimSpace(string(repoGit(t, cloned, check.args...))); got != check.want {
			t.Errorf("git %v: got %q, want %q", check.args, got, check.want)
		}
	}
	if got, err := os.ReadFile(filepath.Join(target, "release.txt")); err != nil || string(got) != "release content" {
		t.Fatalf("checkout: %q, %v", got, err)
	}
	if runtime.GOOS != "windows" {
		if got, err := os.Readlink(filepath.Join(target, "link")); err != nil || got != symlinkTarget {
			t.Fatalf("cloned symlink: %q, %v", got, err)
		}
	}
	if got, err := os.Stat(target); err != nil || !os.SameFile(got, info) || got.Mode().Perm() != info.Mode().Perm() {
		t.Fatalf("clone destination identity and permissions: %v, %v", got, err)
	}
	if err := repo.git.Clone(ctx, repo.Root(), target, CloneOptions{}, nil); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("clone into nonempty destination: %v", err)
	}
	assertNoCloneStages(t, target)
}

func TestCloneRecurseSubmodules(t *testing.T) {
	repo, remote := newSubmoduleTestRepo(t)
	const path = "module name"
	repoGit(t, repo, "submodule", "add", "--", remote, path)
	repoGit(t, repo, "commit", "-m", "add submodule")
	wantHead := strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "HEAD:"+path)))

	git := repo.git
	// Clone strips the test repository's GIT_CONFIG_COUNT override.
	git.Env = slices.Concat(git.Env, []string{"GIT_ALLOW_PROTOCOL=file"})
	for _, test := range []struct {
		name    string
		depth   int
		shallow string
	}{
		{"full", 0, "false"},
		{"shallow", 1, "true"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "target")
			if test.depth > 0 {
				if err := os.Mkdir(target, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			options := CloneOptions{Depth: test.depth, RecurseSubmodules: true}
			if err := git.Clone(t.Context(), repo.Root(), target, options, nil); err != nil {
				t.Fatal(err)
			}
			module, err := git.Open(filepath.Join(target, path))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(string(repoGit(t, module, "rev-parse", "HEAD"))); got != wantHead {
				t.Errorf("submodule HEAD = %q, want %q", got, wantHead)
			}
			if got := strings.TrimSpace(string(repoGit(t, module, "rev-parse", "--is-shallow-repository"))); got != test.shallow {
				t.Errorf("submodule shallow = %q, want %q", got, test.shallow)
			}
			if content, err := os.ReadFile(filepath.Join(target, path, "tracked.txt")); err != nil || string(content) != "second\n" {
				t.Errorf("submodule checkout = %q, %v", content, err)
			}
			assertNoCloneStages(t, dir)
			assertNoCloneStages(t, target)
		})
	}
}

func TestParallelCloneToSameDestination(t *testing.T) {
	repo := newTestRepo(t)
	repoGit(t, repo, "commit", "--allow-empty", "-m", "initial")
	target := filepath.Join(t.TempDir(), "target")
	// A relative source; filepath.Rel fails across Windows volumes.
	t.Chdir(filepath.Dir(repo.Root()))
	source := filepath.Base(repo.Root())
	start := make(chan struct{})
	results := make(chan error, 2)
	ctx := t.Context()
	for range 2 {
		go func() {
			<-start
			results <- repo.git.Clone(ctx, source, target, CloneOptions{}, nil)
		}()
	}
	close(start)
	successes, conflicts := 0, 0
	for range 2 {
		switch err := <-results; {
		case err == nil:
			successes++
		case errors.Is(err, fs.ErrExist):
			conflicts++
		default:
			t.Errorf("unexpected clone result: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("expected one clone to succeed and one conflict, got %d and %d", successes, conflicts)
	}
	if _, err := repo.git.Open(target); err != nil {
		t.Fatalf("open installed clone: %v", err)
	}
	assertNoCloneStages(t, filepath.Dir(target))
}

func TestCloneCancellation(t *testing.T) {
	git := gitTestHelper(t, "error", "HUNCROW_GITX_TEST_ERROR=ready\n")
	for _, existing := range []bool{false, true} {
		dir := t.TempDir()
		target := filepath.Join(dir, "target")
		var original fs.FileInfo
		stagingDir := dir
		if existing {
			stagingDir = target
			if err := os.Mkdir(target, 0o755); err != nil {
				t.Fatal(err)
			}
			var err error
			original, err = os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		var partialErr error
		err := git.Clone(ctx, "unused", target, CloneOptions{}, func(line string) {
			if line != "ready" {
				return
			}
			stages, err := filepath.Glob(filepath.Join(stagingDir, ".huncrow-clone-*"))
			switch {
			case err != nil:
				partialErr = err
			case len(stages) == 1:
				partialErr = os.MkdirAll(filepath.Join(stages[0], "repo", ".git"), 0o755)
			default:
				partialErr = errors.New("expected exactly one clone stage")
			}
			cancel()
		})
		cancel()
		if partialErr != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel (existing %v): setup %v, clone %v", existing, partialErr, err)
		}
		info, statErr := os.Stat(target)
		if !existing && !errors.Is(statErr, fs.ErrNotExist) {
			t.Fatalf("canceled clone left new destination: %v", statErr)
		}
		if existing && (statErr != nil || !os.SameFile(original, info)) {
			t.Fatalf("canceled clone replaced pre-existing destination: %v", statErr)
		}
		assertNoCloneStages(t, stagingDir)
	}
}

func TestCloneDestinationReplaced(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows may prevent renaming a running process's working directory")
	}
	repo := newTestRepo(t)
	repoGit(t, repo, "commit", "--allow-empty", "-m", "initial")
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	renamed := filepath.Join(dir, "original")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	var changed bool
	var renameErr error
	err := repo.git.Clone(t.Context(), repo.Root(), target, CloneOptions{}, func(string) {
		if changed {
			return
		}
		changed = true
		renameErr = os.Rename(target, renamed)
		if renameErr == nil {
			renameErr = os.Mkdir(target, 0o755)
		}
	})
	if renameErr != nil || !errors.Is(err, ErrWorkspaceChanged) {
		t.Fatalf("clone changed destination: rename %v, clone %v", renameErr, err)
	}
	for _, path := range []string{target, renamed} {
		if entries, err := os.ReadDir(path); err != nil || len(entries) != 0 {
			t.Fatalf("clone wrote into %q: %v, %v", path, entries, err)
		}
	}
	assertNoCloneStages(t, dir)
}

func assertNoCloneStages(t *testing.T, dir string) {
	t.Helper()
	if stages, err := filepath.Glob(filepath.Join(dir, ".huncrow-clone-*")); err != nil || len(stages) != 0 {
		t.Fatalf("clone staging entries: %v, %v", stages, err)
	}
}
