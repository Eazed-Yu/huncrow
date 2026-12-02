package gitmulti

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Licoy/huncrow/internal/gitx"
)

const pushChildPath = "libs/child module"

type submodulePushFixture struct {
	targets       []PushTarget
	remotes       [2]string
	before, after [2]string
}

func newSubmodulePushFixture(t *testing.T, git gitx.Git) submodulePushFixture {
	t.Helper()
	parent, seed := newTestRepo(t, git), newTestRepo(t, git)
	fixture := submodulePushFixture{}
	commitSharedFile(t, git, parent, "parent base\n")
	fixture.before[1] = commitSharedFile(t, git, seed, "child base\n")
	fixture.remotes[1] = newPushRemote(t, git, seed)
	testGit(t, git, parent.Root(), "-c", "protocol.file.allow=always", "submodule", "add", "--", fixture.remotes[1], pushChildPath)
	testGit(t, git, parent.Root(), "commit", "-m", "Add submodule")
	fixture.before[0] = testGit(t, git, parent.Root(), "rev-parse", "HEAD")
	fixture.remotes[0] = newPushRemote(t, git, parent)
	child, err := git.Open(filepath.Join(parent.Root(), filepath.FromSlash(pushChildPath)))
	if err != nil {
		t.Fatal(err)
	}
	testGit(t, git, child.Root(), "config", "user.name", "Gitmulti Author")
	testGit(t, git, child.Root(), "config", "user.email", "gitmulti@example.test")
	fixture.after[1] = commitSharedFile(t, git, child, "child outgoing\n")
	testGit(t, git, parent.Root(), "add", "--", pushChildPath)
	testGit(t, git, parent.Root(), "commit", "-m", "Advance gitlink")
	fixture.after[0] = testGit(t, git, parent.Root(), "rev-parse", "HEAD")
	fixture.targets = []PushTarget{
		{Target: Target{Repo: parent, Name: "parent"}, Parent: -1},
		{Target: Target{Repo: child, Name: "child"}, Parent: 0, Path: pushChildPath},
	}
	return fixture
}

func newPushRemote(t *testing.T, git gitx.Git, repo *gitx.Repo) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "remote.git")
	testGit(t, git, "", "init", "--bare", "--template=", "--", bare)
	testGit(t, git, bare, "symbolic-ref", "HEAD", "refs/heads/main")
	testGit(t, git, repo.Root(), "remote", "add", "origin", bare)
	testGit(t, git, repo.Root(), "push", "--set-upstream", "origin", "main")
	return bare
}

func checkPushRemote(t *testing.T, git gitx.Git, bare, branch, want string) {
	t.Helper()
	if got := testGit(t, git, bare, "rev-parse", "refs/heads/"+branch); got != want {
		t.Errorf("%s %s = %s, want %s", bare, branch, got, want)
	}
}

func TestPushPreviewAllSubmodules(t *testing.T) {
	git := newTestGit(t)
	f := newSubmodulePushFixture(t, git)
	parent := f.targets[0].Repo.Root()
	testGit(t, git, parent, "branch", "release", f.before[0])
	testGit(t, git, parent, "tag", "release", f.after[0])
	for _, tt := range []struct {
		name, parentSource, childSource string
		needs, unpushed                 []string
	}{
		{name: "child outgoing", needs: []string{pushChildPath}},
		{name: "child pushes another revision", childSource: f.before[1], unpushed: []string{pushChildPath}},
		{name: "explicit parent source tracks an already pushed child", parentSource: f.before[0]},
		{name: "no gitlink at parent source", parentSource: f.before[0] + "^"},
		{name: "local branch takes precedence over same-named tag", parentSource: "release"},
		{name: "qualified branch", parentSource: "refs/heads/release"},
		{name: "qualified tag", parentSource: "refs/tags/release", needs: []string{pushChildPath}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			targets := slices.Clone(f.targets)
			targets[0].Options = gitx.RemoteOptions{Source: tt.parentSource, Branch: "main"}
			targets[1].Options = gitx.RemoteOptions{Source: tt.childSource, Branch: "main"}
			previews := PushPreviewAll(t.Context(), targets, 1)
			for i, p := range previews {
				if p.Err != nil || p.Skipped || p.Target != targets[i].Target || len(p.Preview.Commits) > 1 {
					t.Fatalf("preview %d = %+v", i, p)
				}
			}
			if !slices.Equal(previews[0].NeedsChild, tt.needs) || !slices.Equal(previews[0].Unpushed, tt.unpushed) {
				t.Errorf("parent preview = %+v, want NeedsChild %v, Unpushed %v", previews[0], tt.needs, tt.unpushed)
			}
		})
	}

	commitSharedFile(t, git, f.targets[1].Repo, "second child outgoing\n")
	limited := PushPreviewAll(t.Context(), f.targets, 1)
	if limited[0].Err != nil || limited[1].Err != nil || !limited[1].Preview.HasMore ||
		len(limited[1].Preview.Commits) != 1 || !slices.Equal(limited[0].Unpushed, []string{pushChildPath}) {
		t.Fatalf("limited previews = %+v", limited)
	}

	testGit(t, git, parent, "update-index", "--cacheinfo", "160000,"+f.after[0]+","+pushChildPath)
	testGit(t, git, parent, "commit", "-m", "Record a child commit absent locally")
	missing := PushPreviewAll(t.Context(), f.targets, 3)
	if missing[0].Err != nil || len(missing[0].NeedsChild) != 0 || !slices.Equal(missing[0].Unpushed, []string{pushChildPath}) {
		t.Fatalf("preview with missing child object = %+v", missing)
	}
}

func TestPushAllOrdersSubmodulesAndProgress(t *testing.T) {
	git := newTestGit(t)
	first, second := newSubmodulePushFixture(t, git), newSubmodulePushFixture(t, git)
	second.targets[1].Parent = 1
	targets := []PushTarget{first.targets[0], second.targets[0], second.targets[1], first.targets[1]}
	var reports []Target
	results := PushAll(t.Context(), targets, func(target Target, line string) {
		// Intentionally unguarded to detect non-serial callbacks under -race.
		reports = append(reports, target)
		if line == "" {
			t.Error("received empty progress line")
		}
	})
	for i, r := range results {
		if r.Err != nil || r.Skipped || r.Target != targets[i].Target || len(r.Blocked) != 0 {
			t.Fatalf("result %d = %+v", i, r)
		}
	}
	want := []Target{targets[2].Target, targets[3].Target, targets[0].Target, targets[1].Target}
	if got := slices.Compact(reports); !slices.Equal(got, want) {
		t.Errorf("progress target order = %v, want %v", got, want)
	}
	for _, fixture := range []submodulePushFixture{first, second} {
		for i, bare := range fixture.remotes {
			checkPushRemote(t, git, bare, "main", fixture.after[i])
		}
	}
}

func TestPushAllRefusesParentNeedingFailedChild(t *testing.T) {
	git := newTestGit(t)
	f := newSubmodulePushFixture(t, git)
	testGit(t, git, f.targets[1].Repo.Root(), "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing.git"))
	results := PushAll(t.Context(), f.targets, nil)
	if results[1].Err == nil || results[1].Skipped {
		t.Fatalf("child result = %+v", results[1])
	}
	checkBlockedPush(t, results[0], false)
	for i, bare := range f.remotes {
		checkPushRemote(t, git, bare, "main", f.before[i])
	}
}

func TestPushAllPushesParentNotNeedingFailedChild(t *testing.T) {
	git := newTestGit(t)
	f := newSubmodulePushFixture(t, git)
	testGit(t, git, f.targets[1].Repo.Root(), "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing.git"))
	// The parent's earlier commit records a submodule commit already on the
	// child's remote, so the child's failure must not keep it from pushing.
	f.targets[0].Options = gitx.RemoteOptions{Source: f.before[0], Branch: "side"}
	results := PushAll(t.Context(), f.targets, nil)
	if results[1].Err == nil {
		t.Fatalf("child result = %+v", results[1])
	}
	if results[0].Err != nil || results[0].Skipped || len(results[0].Blocked) != 0 {
		t.Fatalf("parent result = %+v", results[0])
	}
	checkPushRemote(t, git, f.remotes[0], "side", f.before[0])
}

func TestPushAllChecksRequiredSubmoduleCommits(t *testing.T) {
	git := newTestGit(t)
	f := newSubmodulePushFixture(t, git)
	parent := f.targets[0]
	parent.Options.CheckSubmodules = true
	checkBlockedPush(t, PushAll(t.Context(), []PushTarget{parent}, nil)[0], false)
	checkPushRemote(t, git, f.remotes[0], "main", f.before[0])

	// A child can successfully push another revision without publishing
	// the commit that the parent records. The parent's automatic Git check
	// still needs to block the push.
	f.targets[1].Options = gitx.RemoteOptions{Source: f.before[1], Branch: "main"}
	results := PushAll(t.Context(), f.targets, nil)
	if results[1].Err != nil || results[1].Skipped {
		t.Fatalf("child result = %+v", results[1])
	}
	checkBlockedPush(t, results[0], false)
	checkPushRemote(t, git, f.remotes[0], "main", f.before[0])
}

func checkBlockedPush(t *testing.T, result PushResult, skipped bool) {
	t.Helper()
	var blocked *gitx.SubmoduleNotPushedError
	want := []string{pushChildPath}
	if result.Skipped != skipped || !slices.Equal(result.Blocked, want) || !errors.Is(result.Err, gitx.ErrSubmoduleNotPushed) ||
		!errors.As(result.Err, &blocked) || !slices.Equal(blocked.Paths, want) {
		t.Fatalf("blocked parent = %+v, want Skipped=%t and paths %q", result, skipped, want)
	}
}

func TestPushAllIsolatesRejectedRepositories(t *testing.T) {
	git := newTestGit(t)
	rejected := newTestRemote(t, git, "diverged")
	commitSharedFile(t, git, rejected.local, "divergent local change\n")
	accepted := newTestRepo(t, git)
	commitSharedFile(t, git, accepted, "initial\n")
	bare := newPushRemote(t, git, accepted)
	want := commitSharedFile(t, git, accepted, "outgoing\n")
	targets := []PushTarget{
		{Target: Target{Repo: rejected.local, Name: "rejected"}, Parent: -1},
		{Target: Target{Repo: accepted, Name: "accepted"}, Parent: -1},
	}
	results := PushAll(t.Context(), targets, nil)
	if !errors.Is(results[0].Err, gitx.ErrPushRejected) || results[0].Skipped || results[1].Err != nil || results[1].Skipped {
		t.Fatalf("push results = %+v", results)
	}
	checkPushRemote(t, git, bare, "main", want)
	rejectedBare := testGit(t, git, rejected.local.Root(), "remote", "get-url", "origin")
	checkPushRemote(t, git, rejectedBare, rejected.branch, rejected.after)
}

func TestPushAllRejectsInvalidGraph(t *testing.T) {
	git := newTestGit(t)
	f := newSubmodulePushFixture(t, git)
	for _, tt := range []struct {
		name    string
		parents [2]int
	}{
		{"cycle", [2]int{1, 0}},
		{"self-loop", [2]int{0, -1}},
		{"too large", [2]int{-1, 2}},
		{"too small", [2]int{-2, -1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			targets := slices.Clone(f.targets)
			for i := range targets {
				targets[i].Parent = tt.parents[i]
			}
			results := PushAll(t.Context(), targets, func(Target, string) { t.Error("invalid graph started a push") })
			previews := PushPreviewAll(t.Context(), targets, 1)
			for i := range targets {
				if results[i].Target != targets[i].Target || !errors.Is(results[i].Err, ErrInvalidPushGraph) || results[i].Err != results[0].Err {
					t.Errorf("invalid push result %d = %+v", i, results[i])
				}
				if previews[i].Target != targets[i].Target || !errors.Is(previews[i].Err, ErrInvalidPushGraph) || previews[i].Err != previews[0].Err {
					t.Errorf("invalid preview result %d = %+v", i, previews[i])
				}
			}
		})
	}
	for i, bare := range f.remotes {
		checkPushRemote(t, git, bare, "main", f.before[i])
	}
}

func TestPushAllCancellation(t *testing.T) {
	git := newTestGit(t)
	f := newSubmodulePushFixture(t, git)
	const marker = "test push cancelled"
	installTestHook(t, f.targets[1].Repo, "pre-push", "echo '"+marker+"' >&2\nexit 1\n")
	pending := newTestRepo(t, git)
	before := commitSharedFile(t, git, pending, "before\n")
	bare := newPushRemote(t, git, pending)
	commitSharedFile(t, git, pending, "pending\n")
	targets := append(f.targets, PushTarget{Target: Target{Repo: pending, Name: "pending"}, Parent: -1})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	results := PushAll(ctx, targets, func(target Target, line string) {
		if target == targets[1].Target && line == marker {
			cancel()
		}
	})
	if results[1].Skipped || results[1].Err == nil || !results[2].Skipped || !errors.Is(results[2].Err, context.Canceled) ||
		!errors.Is(results[0].Err, context.Canceled) {
		t.Fatalf("cancelled push results = %+v", results)
	}
	checkBlockedPush(t, results[0], true)
	checkPushRemote(t, git, bare, "main", before)
	checkPushRemote(t, git, f.remotes[0], "main", f.before[0])
}
