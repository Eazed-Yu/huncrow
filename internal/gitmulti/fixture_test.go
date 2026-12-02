package gitmulti

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/gitx"
)

func newTestGit(t *testing.T) gitx.Git {
	t.Helper()
	home := t.TempDir()
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		if strings.HasPrefix(key, "GIT_") || key == "HOME" || key == "XDG_CONFIG_HOME" || key == "USERPROFILE" {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "HOME="+home, "USERPROFILE="+home, "XDG_CONFIG_HOME="+home,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.Join(home, "absent-global-config"), "LC_ALL=C")
	git, err := gitx.DetectContext(t.Context(), env, "")
	if errors.Is(err, gitx.ErrGitMissing) || errors.Is(err, gitx.ErrGitTooOld) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return git
}

func newTestRepo(t *testing.T, git gitx.Git) *gitx.Repo {
	t.Helper()
	dir := t.TempDir()
	testGit(t, git, dir, "init", "--template=")
	testGit(t, git, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	testGit(t, git, dir, "config", "user.name", "Gitmulti Author")
	testGit(t, git, dir, "config", "user.email", "gitmulti@example.test")
	repo, err := git.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func testGit(t *testing.T, git gitx.Git, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), git.Path, args...)
	cmd.Dir, cmd.Env = dir, git.Env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeTestFile(t *testing.T, path, contents string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), mode); err != nil {
		t.Fatal(err)
	}
}

func installTestHook(t *testing.T, repo *gitx.Repo, name, body string) {
	t.Helper()
	dir := filepath.Join(repo.GitDir(), "hooks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, name), "#!/bin/sh\nset -e\n"+body, 0o755)
}

func newTracedCommitTargets(t *testing.T, git gitx.Git) ([]Target, []string) {
	t.Helper()
	var targets []Target
	var traces []string
	for _, name := range []string{"hook rejection", "empty index", "success"} {
		path := filepath.Join(t.TempDir(), "commit-trace.jsonl")
		tracedGit := git
		tracedGit.Env = append(slices.Clone(git.Env), "GIT_TRACE2_EVENT="+path)
		targets = append(targets, Target{Repo: newTestRepo(t, tracedGit), Name: name})
		traces = append(traces, path)
	}
	return targets, traces
}

func readCommitTrace(t *testing.T, path string) (start, exit time.Time) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var session string
	for line := range strings.Lines(string(data)) {
		var event struct {
			Event, SID string
			Time       time.Time
			Argv       []string
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("decode Git trace event %q: %v", line, err)
		}
		if event.Event == "start" && slices.Contains(event.Argv, "commit") {
			start, session = event.Time, event.SID
		}
		if event.Event == "atexit" && event.SID == session {
			exit = event.Time
		}
	}
	if start.IsZero() || exit.IsZero() || exit.Before(start) {
		t.Fatalf("invalid start/exit events in %s: start %s, exit %s", path, start, exit)
	}
	return start, exit
}

const sharedFile = "shared.txt"

type remoteFixture struct {
	local, writer *gitx.Repo
	branch        string
	before, after string
}

func newTestRemote(t *testing.T, git gitx.Git, branch string) remoteFixture {
	t.Helper()
	local, writer := newTestRepo(t, git), newTestRepo(t, git)
	bare := filepath.Join(t.TempDir(), branch+".git")
	testGit(t, git, "", "init", "--bare", "--template=", "--", bare)
	before := commitSharedFile(t, git, local, "base\n")
	testGit(t, git, local.Root(), "remote", "add", "origin", bare)
	testGit(t, git, local.Root(), "push", "--set-upstream", "origin", "main:refs/heads/"+branch)
	testGit(t, git, writer.Root(), "remote", "add", "origin", bare)
	testGit(t, git, writer.Root(), "fetch", "origin")
	testGit(t, git, writer.Root(), "checkout", "-B", "main", "origin/"+branch)
	fixture := remoteFixture{local: local, writer: writer, branch: branch, before: before}
	fixture.after = fixture.pushChange(t, git, "remote change\n")
	return fixture
}

func (f remoteFixture) pushChange(t *testing.T, git gitx.Git, contents string) string {
	t.Helper()
	after := commitSharedFile(t, git, f.writer, contents)
	testGit(t, git, f.writer.Root(), "push", "origin", "main:refs/heads/"+f.branch)
	return after
}

func commitSharedFile(t *testing.T, git gitx.Git, repo *gitx.Repo, contents string) string {
	t.Helper()
	writeTestFile(t, filepath.Join(repo.Root(), sharedFile), contents, 0o644)
	testGit(t, git, repo.Root(), "add", "--", sharedFile)
	testGit(t, git, repo.Root(), "commit", "-m", "Change shared file")
	return testGit(t, git, repo.Root(), "rev-parse", "HEAD")
}
