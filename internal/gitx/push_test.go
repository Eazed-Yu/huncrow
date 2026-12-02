package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPushPreviewAndLease(t *testing.T) {
	left, right := newTestRepo(t), newTestRepo(t)
	bare := newPushTestRemote(t, left, "origin")
	repoGit(t, right, "remote", "add", "origin", bare)
	ctx := t.Context()
	first := commitEmptyBranchTest(t, left, "first")
	checkPushPreview(t, left, RemoteOptions{}, 0, "main", true, false, false, first)
	if err := left.Push(ctx, RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	if err := right.Fetch(ctx, RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	if err := right.Checkout(ctx, "origin/main"); err != nil {
		t.Fatal(err)
	}
	second := commitEmptyBranchTest(t, left, "second")
	if err := left.Push(ctx, RemoteOptions{Branch: "published"}, nil); err != nil {
		t.Fatal(err)
	}
	third := commitEmptyBranchTest(t, left, "third")
	checkPushPreview(t, left, RemoteOptions{Branch: "new"}, 10, "new", true, false, false, third)
	checkPushPreview(t, left, RemoteOptions{}, 1, "main", false, false, true, third)
	checkPushPreview(t, left, RemoteOptions{}, 10, "main", false, false, false, third, second)

	remoteTip := commitEmptyBranchTest(t, right, "remote")
	if err := right.Push(ctx, RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	checkPushPreview(t, left, RemoteOptions{}, 10, "main", false, false, false, third, second)
	for _, o := range []RemoteOptions{{}, {Force: true}} {
		if err := left.Push(ctx, o, nil); !errors.Is(err, ErrPushRejected) {
			t.Fatalf("Push(%+v) = %v, want ErrPushRejected", o, err)
		}
	}
	checkPushRemoteRef(t, left, bare, "refs/heads/main", remoteTip)
	if err := left.Fetch(ctx, RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	checkPushPreview(t, left, RemoteOptions{}, 10, "main", false, true, false, third, second)
	checkPushPreview(t, left, RemoteOptions{Source: first}, 10, "main", false, true, false)
	if err := left.Push(ctx, RemoteOptions{}, nil); !errors.Is(err, ErrPushRejected) {
		t.Fatalf("divergent Push = %v, want ErrPushRejected", err)
	}
	if err := left.Push(ctx, RemoteOptions{Force: true}, nil); err != nil {
		t.Fatal(err)
	}
	checkPushRemoteRef(t, left, bare, "refs/heads/main", third)
}

func TestPushExplicitSourceAndUpstream(t *testing.T) {
	repo := newTestRepo(t)
	bare := newPushTestRemote(t, repo, "origin")
	ctx := t.Context()
	first := commitEmptyBranchTest(t, repo, "first")
	repoGit(t, repo, "branch", "target", first)
	second := commitEmptyBranchTest(t, repo, "second")
	for _, o := range []RemoteOptions{{Source: first}, {Source: "+main", Branch: "target"}, {Source: "--force", Branch: "target"}, {Source: "main", Branch: "+target"}} {
		if args := repo.CommandLine("push", o); args != nil {
			t.Fatalf("CommandLine for invalid options %+v = %q", o, args)
		}
		if _, err := repo.PushPreview(ctx, o, 1); err == nil {
			t.Fatalf("PushPreview accepted invalid options %+v", o)
		}
	}
	checkPushPreview(t, repo, RemoteOptions{Branch: "target"}, 1, "target", true, false, true, second)
	if err := repo.Push(ctx, RemoteOptions{Branch: "target"}, nil); err != nil {
		t.Fatal(err)
	}
	checkPushRemoteRef(t, repo, bare, "refs/heads/target", second)
	if got, want := repo.CommandLine("push", RemoteOptions{}), []string{"git", "push", "origin", "refs/heads/main:refs/heads/target"}; !slices.Equal(got, want) {
		t.Fatalf("CommandLine for differently named upstream = %q, want %q", got, want)
	}
	third := commitEmptyBranchTest(t, repo, "third")
	checkPushPreview(t, repo, RemoteOptions{}, 0, "target", false, false, false, third)
	if err := repo.Push(ctx, RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	checkPushRemoteRef(t, repo, bare, "refs/heads/target", third)
	byCommit := RemoteOptions{Source: first, Branch: "snapshot"}
	if got, want := repo.CommandLine("push", byCommit), []string{"git", "push", "origin", first + ":refs/heads/snapshot"}; !slices.Equal(got, want) {
		t.Fatalf("CommandLine for commit source = %q, want %q", got, want)
	}
	if err := repo.Push(ctx, byCommit, nil); err != nil {
		t.Fatal(err)
	}
	checkPushRemoteRef(t, repo, bare, "refs/heads/snapshot", first)

	for _, step := range []struct {
		branch, upstream string
		setUpstream      bool
	}{
		{branch: "first-target", upstream: "first-target"},
		{branch: "second-target", upstream: "first-target"},
		{branch: "third-target", upstream: "third-target", setUpstream: true},
	} {
		o := RemoteOptions{Source: "target", Branch: step.branch, SetUpstream: step.setUpstream}
		if err := repo.Push(ctx, o, nil); err != nil {
			t.Fatal(err)
		}
		checkPushRemoteRef(t, repo, bare, "refs/heads/"+step.branch, first)
		if got := strings.TrimSpace(string(repoGit(t, repo, "for-each-ref", "--format=%(upstream)", "refs/heads/target"))); got != "refs/remotes/origin/"+step.upstream {
			t.Fatalf("local target upstream = %q, want origin/%s", got, step.upstream)
		}
	}
}

func TestPushUsesOnlyConfiguredRemote(t *testing.T) {
	repo := newTestRepo(t)
	bare := newPushTestRemote(t, repo, "upstream")
	first := commitEmptyBranchTest(t, repo, "first")
	preview, err := repo.PushPreview(t.Context(), RemoteOptions{}, 0)
	if err != nil || preview.Remote != "upstream" || preview.RemoteBranch != "main" || !preview.NewBranch {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	if err := repo.Push(t.Context(), RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	checkPushRemoteRef(t, repo, bare, "refs/heads/main", first)
}

func TestPushTagModes(t *testing.T) {
	repo := newTestRepo(t)
	bare := newPushTestRemote(t, repo, "origin")
	commitEmptyBranchTest(t, repo, "first")
	repoGit(t, repo, "tag", "-a", "-m", "annotated", "v1")
	repoGit(t, repo, "tag", "v2")
	repoGit(t, repo, "config", "push.followTags", "true")
	for _, tt := range []struct {
		mode TagsMode
		flag string
		tags string
	}{
		{TagsNone, "--no-follow-tags", ""},
		{TagsFollow, "--follow-tags", "v1\n"},
		{TagsAll, "--tags", "v1\nv2\n"},
	} {
		head := commitEmptyBranchTest(t, repo, tt.flag)
		o := RemoteOptions{TagsMode: tt.mode}
		args := repo.CommandLine("push", o)
		if !slices.Contains(args, tt.flag) || slices.Contains(args, "--progress") {
			t.Fatalf("CommandLine(%d) = %q", tt.mode, args)
		}
		if err := repo.Push(t.Context(), o, nil); err != nil {
			t.Fatal(err)
		}
		if got := string(pushTestRemoteGit(t, repo, bare, "tag", "--list")); got != tt.tags {
			t.Fatalf("tags for mode %d = %q, want %q", tt.mode, got, tt.tags)
		}
		checkPushRemoteRef(t, repo, bare, "refs/heads/main", head)
	}
}

func TestPushConfiguredForceCannotBypassLease(t *testing.T) {
	repo := newTestRepo(t)
	bare := newPushTestRemote(t, repo, "origin")
	first := commitEmptyBranchTest(t, repo, "first")
	second := commitEmptyBranchTest(t, repo, "second")
	if err := repo.Push(t.Context(), RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	repoGit(t, repo, "reset", "--hard", first)
	repoGit(t, repo, "config", "remote.origin.push", "+refs/heads/main:refs/heads/main")
	for _, o := range []RemoteOptions{{}, {Branch: "refs/heads/main"}} {
		if err := repo.Push(t.Context(), o, nil); !errors.Is(err, ErrPushRejected) {
			t.Fatalf("Push(%+v) = %v, want ErrPushRejected", o, err)
		}
	}
	checkPushRemoteRef(t, repo, bare, "refs/heads/main", second)
	repoGit(t, repo, "config", "--unset", "remote.origin.push")
	repoGit(t, repo, "config", "remote.origin.mirror", "true")
	if err := repo.Push(t.Context(), RemoteOptions{}, nil); err == nil {
		t.Fatal("push unexpectedly succeeded with mirror mode configured")
	}
	checkPushRemoteRef(t, repo, bare, "refs/heads/main", second)
}

func TestPushLegacyRemoteCannotBypassLease(t *testing.T) {
	repo := newTestRepo(t)
	bare := newPushTestRemote(t, repo, "origin")
	first := commitEmptyBranchTest(t, repo, "first")
	second := commitEmptyBranchTest(t, repo, "second")
	repoGit(t, repo, "push", "origin", "main")
	repoGit(t, repo, "remote", "remove", "origin")
	repoGit(t, repo, "reset", "--hard", first)
	legacy := filepath.Join(repo.CommonDir(), "remotes")
	if err := os.Mkdir(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "origin"), []byte("URL: "+bare+"\nPush: +refs/heads/main:refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := repo.Push(t.Context(), RemoteOptions{}, nil); !errors.Is(err, ErrPushRejected) {
		t.Fatalf("Push with legacy remote = %v, want ErrPushRejected", err)
	}
	checkPushRemoteRef(t, repo, bare, "refs/heads/main", second)
}

func TestPushInitialBranchWithSameNamedTag(t *testing.T) {
	repo := newTestRepo(t)
	bare := newPushTestRemote(t, repo, "origin")
	commitEmptyBranchTest(t, repo, "first")
	repoGit(t, repo, "tag", "main")
	second := commitEmptyBranchTest(t, repo, "second")
	if got, want := repo.CommandLine("push", RemoteOptions{}), []string{"git", "push", "--set-upstream", "origin", "refs/heads/main"}; !slices.Equal(got, want) {
		t.Fatalf("CommandLine with an ambiguous short name = %q, want %q", got, want)
	}
	if err := repo.Push(t.Context(), RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	checkPushRemoteRef(t, repo, bare, "refs/heads/main", second)
	if got := string(repoGit(t, repo, "for-each-ref", "--format=%(upstream)", "refs/heads/main")); got != "refs/remotes/origin/main\n" {
		t.Fatalf("upstream after pushing an ambiguous branch = %q", got)
	}
}

func TestFetchPruneAllRemotes(t *testing.T) {
	repo, reader := newTestRepo(t), newTestRepo(t)
	origin := newPushTestRemote(t, repo, "origin")
	other := newPushTestRemote(t, repo, "other")
	first := commitEmptyBranchTest(t, repo, "first")
	if err := repo.Push(t.Context(), RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	repoGit(t, reader, "remote", "add", "origin", origin)
	repoGit(t, reader, "remote", "add", "other", other)
	if err := reader.Fetch(t.Context(), RemoteOptions{Remote: "origin"}, nil); err != nil {
		t.Fatal(err)
	}
	pushTestRemoteGit(t, repo, origin, "update-ref", "-d", "refs/heads/main")
	if err := repo.Push(t.Context(), RemoteOptions{Remote: "other", Branch: "new"}, nil); err != nil {
		t.Fatal(err)
	}
	o := RemoteOptions{Prune: true, AllRemotes: true}
	if got, want := reader.CommandLine("fetch", o), []string{"git", "fetch", "--prune", "--all"}; !slices.Equal(got, want) {
		t.Fatalf("CommandLine(fetch) = %q, want %q", got, want)
	}
	if err := reader.Fetch(t.Context(), o, nil); err != nil {
		t.Fatal(err)
	}
	if got := string(repoGit(t, reader, "for-each-ref", "--format=%(objectname) %(refname)", "refs/remotes")); got != first+" refs/remotes/other/new\n" {
		t.Fatalf("tracking refs after fetching all with prune = %q", got)
	}
}

func checkPushPreview(t *testing.T, repo *Repo, o RemoteOptions, limit int, branch string, newBranch, diverged, more bool, hashes ...string) {
	t.Helper()
	preview, err := repo.PushPreview(t.Context(), o, limit)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Remote != "origin" || preview.RemoteBranch != branch || preview.NewBranch != newBranch || preview.Diverged != diverged || preview.HasMore != more {
		t.Fatalf("PushPreview(%+v, %d) = %+v", o, limit, preview)
	}
	var got []string
	for _, commit := range preview.Commits {
		got = append(got, commit.Hash)
	}
	if !slices.Equal(got, hashes) {
		t.Fatalf("PushPreview(%+v, %d) commits = %q, want %q", o, limit, got, hashes)
	}
}

func newPushTestRemote(t *testing.T, repo *Repo, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "remote.git")
	if _, err := repo.git.run(t.Context(), "", commandOptions{}, "init", "--bare", "--", dir); err != nil {
		t.Fatal(err)
	}
	repoGit(t, repo, "remote", "add", name, dir)
	return dir
}

func pushTestRemoteGit(t *testing.T, repo *Repo, dir string, args ...string) []byte {
	t.Helper()
	out, err := repo.git.run(t.Context(), dir, commandOptions{}, args...)
	if err != nil {
		t.Fatalf("git %v in bare repository: %v", args, err)
	}
	return out
}

func checkPushRemoteRef(t *testing.T, repo *Repo, bare, ref, want string) {
	t.Helper()
	if got := strings.TrimSpace(string(pushTestRemoteGit(t, repo, bare, "rev-parse", "--verify", ref))); got != want {
		t.Fatalf("remote %s = %q, want %q", ref, got, want)
	}
}
