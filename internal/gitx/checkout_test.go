package gitx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestCheckoutRemoteTracking(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	base := commitEmptyBranchTest(t, repo, "base")
	addBranchTestRemote(t, repo)
	repoGit(t, repo, "push", "origin", "main:refs/heads/feature")

	if err := repo.CheckoutRemote(ctx, "origin/feature", "working"); err != nil {
		t.Fatal(err)
	}
	if branch := readGitStatus(t, repo); branch.Branch != "working" || branch.Upstream != "origin/feature" || branch.Head != base {
		t.Fatalf("new tracking checkout = %+v", branch)
	}
	updated := commitEmptyBranchTest(t, repo, "local progress")
	if err := repo.Checkout(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	if err := repo.CheckoutRemote(ctx, "refs/remotes/origin/feature", "working"); err != nil {
		t.Fatal(err)
	}
	if branch := readGitStatus(t, repo); branch.Branch != "working" || branch.Head != updated {
		t.Fatalf("existing tracking checkout = %+v", branch)
	}

	repoGit(t, repo, "branch", "origin/feature")
	repoGit(t, repo, "branch", "impostor")
	if err := repo.SetUpstream(ctx, "impostor", "refs/heads/origin/feature"); err != nil {
		t.Fatal(err)
	}
	if err := repo.CheckoutRemote(ctx, "origin/feature", "impostor"); err == nil {
		t.Fatal("CheckoutRemote accepted a local upstream with the same short name")
	}
	if err := repo.CheckoutRemote(ctx, "origin/feature", "main"); err == nil {
		t.Fatal("CheckoutRemote accepted an existing branch without an upstream")
	}
	if err := repo.CheckoutRemote(ctx, "origin/missing", "working"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("CheckoutRemote with an unknown remote branch = %v", err)
	}

	repoGit(t, repo, "tag", "-a", "-m", "annotated", "revision", base)
	if err := repo.CheckoutRevision(ctx, "revision"); err != nil {
		t.Fatal(err)
	}
	if status := readGitStatus(t, repo); !status.Detached || status.Head != base {
		t.Fatalf("CheckoutRevision = %+v", status)
	}
}

func TestCheckoutReportsLocalChanges(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	paths := []string{"tracked.txt"}
	if runtime.GOOS != "windows" {
		paths = append(paths, " leading and trailing ", `"quoted"`, "contains\ttab", "contains\nnewline")
	}
	for _, path := range paths {
		putGitFile(t, repo, path, "base\n")
	}
	repoGit(t, repo, "add", "--all")
	commitEmptyBranchTest(t, repo, "base")
	repoGit(t, repo, "switch", "-c", "target")
	for _, path := range paths {
		putGitFile(t, repo, path, "target\n")
	}
	putGitFile(t, repo, "untracked.txt", "tracked only on target\n")
	repoGit(t, repo, "add", "--all")
	target := commitEmptyBranchTest(t, repo, "target")
	addBranchTestRemote(t, repo)
	repoGit(t, repo, "push", "origin", "target")
	repoGit(t, repo, "switch", "main")
	for _, path := range paths {
		putGitFile(t, repo, path, "local edit\n")
	}
	putGitFile(t, repo, "untracked.txt", "local untracked file\n")
	want := append(paths, "untracked.txt")
	slices.Sort(want)

	assertOverwrite := func(err error) {
		t.Helper()
		var overwrite *LocalChangesError
		if !errors.As(err, &overwrite) || !errors.Is(err, ErrLocalChanges) {
			t.Fatalf("checkout error = %v", err)
		}
		slices.Sort(overwrite.Files)
		if !slices.Equal(overwrite.Files, want) {
			t.Fatalf("overwrite files = %q, want %q", overwrite.Files, want)
		}
	}
	assertOverwrite(repo.Checkout(ctx, "target"))
	assertOverwrite(repo.CheckoutRemote(ctx, "origin/target", "remote-copy"))
	repoGit(t, repo, "config", "advice.commitBeforeMerge", "false")
	assertOverwrite(repo.CheckoutRevision(ctx, target))
	if branch := readGitStatus(t, repo).Branch; branch != "main" {
		t.Fatalf("failed checkouts left HEAD on %q", branch)
	}
}

func TestSmartCheckoutRestoresUnstaged(t *testing.T) {
	repo := newSmartCheckoutRepo(t)
	ctx := t.Context()
	putGitFile(t, repo, "saved.txt", "separate saved change")
	repoGit(t, repo, "stash", "push", "--include-untracked", "-m", "previous")
	stashes := string(repoGit(t, repo, "stash", "list", "--format=%H"))

	putGitFile(t, repo, "keep.txt", "local edit\n")
	putGitFile(t, repo, "new.txt", "staged addition\n")
	repoGit(t, repo, "add", "--", "keep.txt", "new.txt")
	putGitFile(t, repo, "untracked.txt", "working tree addition\n")
	addBranchTestRemote(t, repo)
	repoGit(t, repo, "push", "origin", "target")
	if err := repo.SmartCheckout(ctx, CheckoutTarget{Branch: "working", RemoteBranch: "origin/target"}); err != nil {
		t.Fatal(err)
	}
	status := readGitStatus(t, repo)
	if status.Branch != "working" || status.Upstream != "origin/target" || len(status.Files) != 3 {
		t.Fatalf("working tree after SmartCheckout = %+v", status)
	}
	if staged := repoGit(t, repo, "diff", "--cached", "--name-only"); len(staged) != 0 {
		t.Fatalf("SmartCheckout left staged files %q", staged)
	}
	for path, want := range map[string]string{
		"keep.txt": "local edit\n", "new.txt": "staged addition\n", "untracked.txt": "working tree addition\n",
	} {
		got, err := os.ReadFile(filepath.Join(repo.Root(), path))
		if err != nil || string(got) != want {
			t.Fatalf("restored %q = %q, %v", path, got, err)
		}
	}
	if got := string(repoGit(t, repo, "stash", "list", "--format=%H")); got != stashes {
		t.Fatalf("stash stack after SmartCheckout = %q, want %q", got, stashes)
	}
}

func TestSmartCheckoutKeepsConflictedStash(t *testing.T) {
	for _, tt := range []struct{ name, path string }{
		{name: "tracked", path: "shared.txt"},
		{name: "untracked", path: "target-only.txt"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := newSmartCheckoutRepo(t)
			putGitFile(t, repo, tt.path, "local edit\n")
			err := repo.SmartCheckout(t.Context(), CheckoutTarget{Branch: "target"})
			if !errors.Is(err, ErrStashConflict) {
				t.Fatalf("SmartCheckout conflict = %v", err)
			}
			if tt.name == "untracked" {
				var overwrite *LocalChangesError
				if !errors.As(err, &overwrite) || !slices.Equal(overwrite.Files, []string{tt.path}) {
					t.Fatalf("untracked conflict paths = %v", err)
				}
			}
			if ref := string(repoGit(t, repo, "symbolic-ref", "HEAD")); ref != "refs/heads/target\n" {
				t.Fatalf("HEAD after conflicting SmartCheckout = %q", ref)
			}
			if stashes := string(repoGit(t, repo, "stash", "list", "--format=%s")); stashes != "On main: huncrow: smart checkout to target\n" {
				t.Fatalf("stash after conflicting SmartCheckout = %q", stashes)
			}
		})
	}
}

func TestSmartCheckoutRollsBack(t *testing.T) {
	for _, outcome := range []string{"missing", "hook", "hook from detached HEAD"} {
		t.Run(outcome, func(t *testing.T) {
			repo := newSmartCheckoutRepo(t)
			target := "target"
			if outcome == "missing" {
				addBranchTestRemote(t, repo)
				repoGit(t, repo, "push", "origin", "target")
				target = "origin/target" // Without RemoteBranch, only local refs are accepted.
			} else {
				if outcome == "hook from detached HEAD" {
					repoGit(t, repo, "switch", "--detach", "HEAD")
				}
				hook := filepath.Join(repo.GitDir(), "hooks", "post-checkout")
				body := "#!/bin/sh\nif test \"$(git symbolic-ref -q HEAD)\" = refs/heads/target; then\n  echo test-post-checkout-failure >&2\n  exit 7\nfi\n"
				if err := os.WriteFile(hook, []byte(body), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			putGitFile(t, repo, "keep.txt", "part staged\n")
			repoGit(t, repo, "add", "--", "keep.txt")
			putGitFile(t, repo, "keep.txt", "part unstaged\n")
			putGitFile(t, repo, "untracked.txt", "untracked\n")
			before := repoGit(t, repo, "status", "--porcelain=v2", "-z", "--branch")
			err := repo.SmartCheckout(t.Context(), CheckoutTarget{Branch: target})
			if outcome == "missing" && !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("SmartCheckout with missing local branch = %v", err)
			}
			if outcome != "missing" && (err == nil || !strings.Contains(err.Error(), "test-post-checkout-failure")) {
				t.Fatalf("SmartCheckout after failed hook = %v", err)
			}
			if after := repoGit(t, repo, "status", "--porcelain=v2", "-z", "--branch"); !slices.Equal(after, before) {
				t.Fatalf("status after rollback = %q, want %q", after, before)
			}
			if index := string(repoGit(t, repo, "show", ":keep.txt")); index != "part staged\n" {
				t.Fatalf("staged contents after rollback = %q", index)
			}
			if stashes := repoGit(t, repo, "stash", "list"); len(stashes) != 0 {
				t.Fatalf("stash left after rollback = %q", stashes)
			}
		})
	}
}

func TestSmartCheckoutKeepsStashWhenRollbackBlocked(t *testing.T) {
	repo := newSmartCheckoutRepo(t)
	hook := filepath.Join(repo.GitDir(), "hooks", "post-checkout")
	body := "#!/bin/sh\nprintf 'hook edit\\n' > shared.txt\necho test-post-checkout-failure >&2\nexit 7\n"
	if err := os.WriteFile(hook, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	putGitFile(t, repo, "keep.txt", "original edit\n")
	err := repo.SmartCheckout(t.Context(), CheckoutTarget{Branch: "target"})
	if !errors.Is(err, ErrLocalChanges) || !strings.Contains(err.Error(), "test-post-checkout-failure") {
		t.Fatalf("SmartCheckout when rollback is blocked = %v", err)
	}
	if ref := string(repoGit(t, repo, "symbolic-ref", "HEAD")); ref != "refs/heads/target\n" {
		t.Fatalf("HEAD after blocked rollback = %q", ref)
	}
	if stashed := string(repoGit(t, repo, "show", "refs/stash:keep.txt")); stashed != "original edit\n" {
		t.Fatalf("stash after blocked rollback = %q", stashed)
	}
	got, err := os.ReadFile(filepath.Join(repo.Root(), "shared.txt"))
	if err != nil || string(got) != "hook edit\n" {
		t.Fatalf("hook edit after blocked rollback = %q, %v", got, err)
	}
}

func TestSmartCheckoutCleanTree(t *testing.T) {
	repo := newSmartCheckoutRepo(t)
	if err := repo.SmartCheckout(t.Context(), CheckoutTarget{Branch: "target"}); err != nil {
		t.Fatal(err)
	}
	if status := readGitStatus(t, repo); status.Branch != "target" || len(status.Files) != 0 {
		t.Fatalf("status after clean SmartCheckout = %+v", status)
	}
	if stashes := repoGit(t, repo, "stash", "list"); len(stashes) != 0 {
		t.Fatalf("stash created for a clean worktree = %q", stashes)
	}
}

func TestSmartCheckoutKeepsIdenticalPriorStash(t *testing.T) {
	for _, target := range []string{"target", "missing"} {
		t.Run(target, func(t *testing.T) {
			repo := newSmartCheckoutRepo(t)
			repo.git.Env = append(repo.git.Env, "GIT_AUTHOR_DATE=2024-04-01T12:30:00Z", "GIT_COMMITTER_DATE=2024-04-01T12:30:00Z")
			putGitFile(t, repo, "keep.txt", "local edit\n")
			repoGit(t, repo, "stash", "push", "--include-untracked", "-m", "huncrow: smart checkout to "+target)
			repoGit(t, repo, "stash", "apply")
			before := repoGit(t, repo, "stash", "list", "--format=%H")

			err := repo.SmartCheckout(t.Context(), CheckoutTarget{Branch: target})
			if target == "target" && err != nil || target == "missing" && !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("SmartCheckout(%q) = %v", target, err)
			}
			if after := repoGit(t, repo, "stash", "list", "--format=%H"); !slices.Equal(after, before) {
				t.Fatalf("stash history = %q, want %q", after, before)
			}
			got, err := os.ReadFile(filepath.Join(repo.Root(), "keep.txt"))
			if err != nil || string(got) != "local edit\n" {
				t.Fatalf("restored files = %q, %v", got, err)
			}
		})
	}
}

func newSmartCheckoutRepo(t *testing.T) *Repo {
	t.Helper()
	repo := newTestRepo(t)
	putGitFile(t, repo, "keep.txt", "unchanged on both branches\n")
	putGitFile(t, repo, "shared.txt", "base\n")
	repoGit(t, repo, "add", "--all")
	commitEmptyBranchTest(t, repo, "base")
	repoGit(t, repo, "switch", "-c", "target")
	putGitFile(t, repo, "shared.txt", "target edit\n")
	putGitFile(t, repo, "target-only.txt", "tracked on target\n")
	repoGit(t, repo, "add", "--all")
	commitEmptyBranchTest(t, repo, "target")
	repoGit(t, repo, "switch", "main")
	return repo
}
