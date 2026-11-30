package gitx

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRemoteLifecycle(t *testing.T) {
	left, right := newTestRepo(t), newTestRepo(t)
	ctx := t.Context()
	bare := filepath.Join(t.TempDir(), "remote.git")
	if _, err := left.git.run(ctx, "", commandOptions{}, "init", "--bare", "--", bare); err != nil {
		t.Fatal(err)
	}
	repoGit(t, left, "remote", "add", "origin", bare)
	repoGit(t, right, "remote", "add", "origin", bare)

	first := commitEmptyBranchTest(t, left, "first")
	repoGit(t, left, "tag", "v1")
	if got, want := left.CommandLine("push", RemoteOptions{Tags: true}), []string{"git", "push", "--tags", "--set-upstream", "origin", "main"}; !slices.Equal(got, want) {
		t.Fatalf("initial CommandLine = %q, want %q", got, want)
	}
	var progress []string
	if err := left.Push(ctx, RemoteOptions{Tags: true}, func(line string) { progress = append(progress, line) }); err != nil {
		t.Fatal(err)
	}
	if len(progress) == 0 {
		t.Fatal("push did not report progress")
	}
	if upstream := string(repoGit(t, left, "for-each-ref", "--format=%(upstream)", "refs/heads/main")); upstream != "refs/remotes/origin/main\n" {
		t.Fatalf("initial push upstream = %q", upstream)
	}
	if got := left.CommandLine("push", RemoteOptions{}); !slices.Equal(got, []string{"git", "push"}) {
		t.Fatalf("tracked push CommandLine = %q", got)
	}
	if err := left.UndoLastCommit(ctx); !errors.Is(err, ErrPushed) {
		t.Fatalf("UndoLastCommit = %v, want ErrPushed", err)
	}

	if err := right.Fetch(ctx, RemoteOptions{Tags: true}, nil); err != nil {
		t.Fatal(err)
	}
	if got := string(repoGit(t, right, "tag", "--list")); got != "v1\n" {
		t.Fatalf("fetched tags = %q", got)
	}
	if err := right.Checkout(ctx, "origin/main"); err != nil {
		t.Fatal(err)
	}
	if got := remoteHead(t, right); got != first {
		t.Fatalf("checked-out commit = %s, want %s", got, first)
	}
	second := commitEmptyBranchTest(t, right, "second")
	if err := right.Push(ctx, RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	if err := left.Fetch(ctx, RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(repoGit(t, left, "rev-parse", "origin/main"))); got != second {
		t.Fatalf("fetched remote commit = %s, want %s", got, second)
	}
	if err := left.Pull(ctx, RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	if got := remoteHead(t, left); got != second {
		t.Fatalf("fast-forward commit = %s, want %s", got, second)
	}

	local := commitEmptyBranchTest(t, left, "divergent local")
	commitEmptyBranchTest(t, right, "divergent remote")
	if err := right.Push(ctx, RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	repoGit(t, left, "config", "pull.rebase", "true")
	if err := left.Pull(ctx, RemoteOptions{}, nil); err == nil {
		t.Fatal("divergent pull succeeded")
	}
	if got := remoteHead(t, left); got != local {
		t.Fatalf("divergent pull changed HEAD from %s to %s", local, got)
	}
	status := readGitStatus(t, left)
	if status.Merging || status.Rebasing || status.Ahead != 1 || status.Behind != 1 {
		t.Fatalf("status after refusing divergent pull = %+v", status)
	}

	latest := commitEmptyBranchTest(t, right, "updated remote")
	if err := right.Push(ctx, RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	if err := left.Push(ctx, RemoteOptions{Force: true}, nil); err == nil || !strings.Contains(err.Error(), "stale info") {
		t.Fatalf("force-with-lease with a stale tracking ref = %v", err)
	}
	if got := string(repoGit(t, right, "ls-remote", "origin", "refs/heads/main")); got != latest+"\trefs/heads/main\n" {
		t.Fatalf("remote changed after stale lease: %q", got)
	}
}

func TestRemoteCommandLine(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	commitEmptyBranchTest(t, repo, "init")
	if err := repo.CreateBranch(ctx, "other", "", false); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		op   string
		opts RemoteOptions
		want []string
	}{
		{op: "fetch", want: []string{"git", "fetch"}},
		{op: "fetch", opts: RemoteOptions{Branch: "main", Tags: true}, want: []string{"git", "fetch", "--tags", "origin", "main"}},
		{op: "pull", opts: RemoteOptions{Remote: "upstream", Branch: "main"}, want: []string{"git", "pull", "--ff-only", "--no-rebase", "upstream", "main"}},
		{op: "push", want: []string{"git", "push", "--set-upstream", "origin", "main"}},
		{op: "push", opts: RemoteOptions{Remote: "upstream", Branch: "refs/heads/other:refs/heads/server", Force: true}, want: []string{"git", "push", "--force-with-lease", "--set-upstream", "upstream", "refs/heads/other:refs/heads/server"}},
		{op: "push", opts: RemoteOptions{Branch: "HEAD:server"}, want: []string{"git", "push", "--set-upstream", "origin", "HEAD:server"}},
		{op: "push", opts: RemoteOptions{Branch: ":refs/heads/remove"}, want: []string{"git", "push", "origin", ":refs/heads/remove"}},
		{op: "push", opts: RemoteOptions{Branch: "main:refs/tags/v1"}, want: []string{"git", "push", "origin", "main:refs/tags/v1"}},
		{op: "push", opts: RemoteOptions{Branch: "+main:main"}},
		{op: "push", opts: RemoteOptions{Remote: "--force"}},
		{op: "pull", opts: RemoteOptions{Branch: "--rebase"}},
		{op: "reset"},
	} {
		if got := repo.CommandLine(tt.op, tt.opts); !slices.Equal(got, tt.want) {
			t.Errorf("CommandLine(%q, %+v) = %q, want %q", tt.op, tt.opts, got, tt.want)
		}
	}
	for _, opt := range []RemoteOptions{{Branch: "+main:main", Force: true}, {Remote: "--force"}, {Branch: "--no-verify"}} {
		if err := repo.Push(ctx, opt, nil); err == nil {
			t.Errorf("Push accepted invalid options %+v", opt)
		}
	}

	for _, ref := range []string{"refs/heads/--force", "refs/heads/+force"} {
		repoGit(t, repo, "update-ref", ref, "HEAD")
		repoGit(t, repo, "symbolic-ref", "HEAD", ref)
		want := []string{"git", "push", "--set-upstream", "origin", ref}
		if got := repo.CommandLine("push", RemoteOptions{}); !slices.Equal(got, want) {
			t.Fatalf("CommandLine with HEAD at %q = %q, want %q", ref, got, want)
		}
	}
}

func remoteHead(t *testing.T, repo *Repo) string {
	t.Helper()
	return strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "HEAD")))
}
