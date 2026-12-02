package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestUpdateMethods(t *testing.T) {
	for _, tt := range []struct {
		name   string
		method UpdateMethod
	}{
		{"merge", UpdateMerge},
		{"rebase", UpdateRebase},
		{"fast-forward", UpdateFastForward},
	} {
		t.Run(tt.name, func(t *testing.T) {
			local, upstream := newUpdateTestRepos(t)
			options := UpdateOptions{Method: tt.method}
			first := remoteHead(t, local)
			if got, err := local.Update(t.Context(), options, nil); err != nil || got != (UpdateResult{first, first}) {
				t.Fatalf("up-to-date Update = %+v, %v", got, err)
			}
			fastForward := commitIntegrationFile(t, upstream, "first.txt", "incoming\n", "first change")
			pushUpdateTestUpstream(t, upstream)
			var progress []string
			if got, err := local.Update(t.Context(), options, func(line string) { progress = append(progress, line) }); err != nil || got != (UpdateResult{first, fastForward}) {
				t.Fatalf("fast-forward Update = %+v, %v, want %s to %s", got, err, first, fastForward)
			}
			if len(progress) == 0 {
				t.Fatal("Update did not report fetch progress")
			}
			before := commitIntegrationFile(t, local, "local.txt", "local\n", "local change")
			incoming := commitIntegrationFile(t, upstream, "incoming.txt", "upstream\n", "incoming change")
			pushUpdateTestUpstream(t, upstream)
			got, err := local.Update(t.Context(), options, nil)
			if got.Before != before || got.After != remoteHead(t, local) {
				t.Fatalf("diverged Update returned wrong HEAD range: %+v, %v", got, err)
			}
			if tt.method == UpdateFastForward {
				if !errors.Is(err, ErrNotFastForward) || got.After != before {
					t.Fatalf("diverged fast-forward Update = %+v, %v", got, err)
				}
				return
			}
			if err != nil || got.After == before {
				t.Fatalf("diverged %s Update = %+v, %v", tt.name, got, err)
			}
			parents := strings.Fields(string(repoGit(t, local, "show", "-s", "--format=%P", "HEAD")))
			want := []string{incoming}
			if tt.method == UpdateMerge {
				want = []string{before, incoming}
			}
			if !slices.Equal(parents, want) {
				t.Fatalf("%s parents = %v, want %v", tt.name, parents, want)
			}
		})
	}
}

func TestUpdateConflicts(t *testing.T) {
	for _, tt := range []struct {
		name   string
		method UpdateMethod
		legacy bool
	}{
		{"merge", UpdateMerge, false},
		{"rebase", UpdateRebase, false},
		{"manual-stash", UpdateMerge, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			local, upstream := newUpdateTestRepos(t)
			commitIntegrationFile(t, local, "shared.txt", "local\n", "local change")
			commitIntegrationFile(t, upstream, "shared.txt", "upstream\n", "incoming change")
			pushUpdateTestUpstream(t, upstream)
			if tt.legacy {
				local.git.Version = "2.25.5"
				putGitFile(t, local, "scratch.txt", "local work\n")
			}
			_, err := local.Update(t.Context(), UpdateOptions{Method: tt.method, AutoStash: tt.legacy}, nil)
			if !errors.Is(err, ErrConflicts) {
				t.Fatalf("conflicting Update = %v, want ErrConflicts", err)
			}
			status := readGitStatus(t, local)
			if status.Merging != (tt.method == UpdateMerge) || status.Rebasing != (tt.method == UpdateRebase) ||
				len(status.Files) != 1 || status.Files[0].Path != "shared.txt" || !status.Files[0].Conflict {
				t.Fatalf("conflicting Update status = %+v", status)
			}
			if tt.legacy {
				stashes, err := local.Stashes(t.Context())
				if err != nil || len(stashes) != 1 || !strings.HasPrefix(stashes[0].Message, "huncrow: update autostash ") {
					t.Fatalf("saved work after conflicting Update = %+v, %v", stashes, err)
				}
				if got := string(repoGit(t, local, "show", stashes[0].Hash+":scratch.txt")); got != "local work\n" {
					t.Fatalf("stashed work = %q", got)
				}
			}
		})
	}
}

func TestUpdateWithoutUpstream(t *testing.T) {
	repo := newTestRepo(t)
	commitEmptyBranchTest(t, repo, "base")
	if _, err := repo.Update(t.Context(), UpdateOptions{}, nil); err == nil || !strings.Contains(err.Error(), "has no upstream") {
		t.Fatalf("Update without an upstream = %v", err)
	}
}

func TestUpdateLocalChanges(t *testing.T) {
	for _, tt := range []struct {
		name   string
		method UpdateMethod
		staged bool
	}{
		{"merge", UpdateMerge, false},
		{"rebase-unstaged", UpdateRebase, false},
		{"rebase-staged", UpdateRebase, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			local, upstream := newUpdateTestRepos(t)
			repoGit(t, local, "config", "merge.autoStash", "true")
			repoGit(t, local, "config", "rebase.autoStash", "true")
			commitIntegrationFile(t, upstream, "shared.txt", "upstream\n", "incoming change")
			pushUpdateTestUpstream(t, upstream)
			putGitFile(t, local, "shared.txt", "local work\n")
			if tt.staged {
				repoGit(t, local, "add", "shared.txt")
			}
			_, err := local.Update(t.Context(), UpdateOptions{Method: tt.method}, nil)
			var changes *LocalChangesError
			if !errors.As(err, &changes) || !slices.Equal(changes.Files, []string{"shared.txt"}) {
				t.Fatalf("dirty Update = %v, want LocalChangesError for shared.txt", err)
			}
			if got := strings.TrimSpace(string(repoGit(t, local, "stash", "list"))); got != "" {
				t.Fatalf("Update with AutoStash disabled created %q", got)
			}
		})
	}
}

func TestUpdateRestoresAutostash(t *testing.T) {
	for _, tt := range []struct {
		name   string
		method UpdateMethod
		legacy bool
	}{
		{"merge", UpdateMerge, false},
		{"rebase", UpdateRebase, false},
		{"manual-stash", UpdateMerge, true},
		{"manual-fast-forward", UpdateFastForward, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			local, upstream := newUpdateTestRepos(t)
			if tt.legacy {
				local.git.Version = "2.25.5"
			}
			existingStash := existingUpdateTestStash(t, local)
			putGitFile(t, local, "scratch.txt", "staged\n")
			repoGit(t, local, "add", "scratch.txt")
			putGitFile(t, local, "scratch.txt", "unstaged\n")
			incoming := commitIntegrationFile(t, upstream, "shared.txt", "upstream\n", "incoming change")
			pushUpdateTestUpstream(t, upstream)
			if got, err := local.Update(t.Context(), UpdateOptions{Method: tt.method, AutoStash: true}, nil); err != nil || got.After != incoming {
				t.Fatalf("Update with AutoStash = %+v, %v", got, err)
			}
			if got, err := os.ReadFile(filepath.Join(local.Root(), "scratch.txt")); err != nil || string(got) != "unstaged\n" {
				t.Fatalf("working-tree content after Update = %q, %v", got, err)
			}
			if tt.legacy || !local.git.versionAtLeast(2, 27) && tt.method == UpdateMerge {
				if got := string(repoGit(t, local, "show", ":scratch.txt")); got != "staged\n" {
					t.Fatalf("index content after manual autostash = %q", got)
				}
			}
			if got := string(repoGit(t, local, "stash", "list", "--format=%H")); got != existingStash {
				t.Fatalf("stash list after Update = %q, want %q", got, existingStash)
			}
		})
	}
}

func TestUpdateAutostashRestoreConflicts(t *testing.T) {
	for _, tt := range []struct {
		name   string
		method UpdateMethod
		legacy bool
	}{
		{"native-merge", UpdateMerge, false},
		{"native-rebase", UpdateRebase, false},
		{"manual-merge", UpdateMerge, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			local, upstream := newUpdateTestRepos(t)
			if tt.legacy {
				local.git.Version = "2.25.5"
			}
			incoming := commitIntegrationFile(t, upstream, "shared.txt", "upstream\n", "incoming change")
			pushUpdateTestUpstream(t, upstream)
			putGitFile(t, local, "shared.txt", "local work\n")
			got, err := local.Update(t.Context(), UpdateOptions{Method: tt.method, AutoStash: true}, nil)
			if !errors.Is(err, ErrConflicts) || !errors.Is(err, ErrStashConflict) || got.After != incoming {
				t.Fatalf("Update with conflicting autostash = %+v, %v", got, err)
			}
			status := readGitStatus(t, local)
			if len(status.Files) != 1 || !status.Files[0].Conflict || status.Merging || status.Rebasing {
				t.Fatalf("status after conflicting stash restore = %+v", status)
			}
			if got := string(repoGit(t, local, "show", "refs/stash:shared.txt")); got != "local work\n" {
				t.Fatalf("retained stash content = %q", got)
			}
		})
	}
}

func TestUpdateManualAutostashFailedMerge(t *testing.T) {
	local, upstream := newUpdateTestRepos(t)
	local.git.Version = "2.25.5"
	before := commitIntegrationFile(t, local, "local.txt", "local\n", "local change")
	commitIntegrationFile(t, upstream, "incoming.txt", "upstream\n", "incoming change")
	pushUpdateTestUpstream(t, upstream)
	existingStash := existingUpdateTestStash(t, local)
	putGitFile(t, local, "scratch.txt", "staged work\n")
	repoGit(t, local, "add", "scratch.txt")
	got, err := local.Update(t.Context(), UpdateOptions{Method: UpdateFastForward, AutoStash: true}, nil)
	if !errors.Is(err, ErrNotFastForward) || got != (UpdateResult{Before: before, After: before}) {
		t.Fatalf("failed manual-autostash Update = %+v, %v", got, err)
	}
	if got := string(repoGit(t, local, "show", ":scratch.txt")); got != "staged work\n" {
		t.Fatalf("index content after failed Update = %q", got)
	}
	if got := string(repoGit(t, local, "stash", "list", "--format=%H")); got != existingStash {
		t.Fatalf("stash list after failed Update = %q, want %q", got, existingStash)
	}
}

func TestUpdateManualAutostashPreservesExistingMerge(t *testing.T) {
	local, upstream := newUpdateTestRepos(t)
	local.git.Version = "2.25.5"
	commitIntegrationFile(t, upstream, "incoming.txt", "upstream\n", "incoming change")
	pushUpdateTestUpstream(t, upstream)
	repoGit(t, local, "fetch", "upstream")
	if err := local.Merge(t.Context(), "refs/remotes/upstream/server", MergeOptions{NoFF: true, NoCommit: true}); err != nil {
		t.Fatal(err)
	}
	_, err := local.Update(t.Context(), UpdateOptions{AutoStash: true}, nil)
	if err == nil || !strings.Contains(err.Error(), "operation in progress (MERGE_HEAD)") {
		t.Fatalf("Update during a pre-existing merge = %v", err)
	}
	status := readGitStatus(t, local)
	if !status.Merging || len(status.Files) != 1 || status.Files[0].Path != "incoming.txt" || status.Files[0].Index != 'A' {
		t.Fatalf("pre-existing merge status = %+v", status)
	}
	if stashes, err := local.Stashes(t.Context()); err != nil || len(stashes) != 0 {
		t.Fatalf("pre-existing merge unexpectedly stashed: %+v, %v", stashes, err)
	}
}

func existingUpdateTestStash(t *testing.T, repo *Repo) string {
	t.Helper()
	putGitFile(t, repo, "scratch.txt", "saved earlier\n")
	if err := repo.StashPush(t.Context(), StashOptions{Message: "user stash"}); err != nil {
		t.Fatal(err)
	}
	return string(repoGit(t, repo, "stash", "list", "--format=%H"))
}

func newUpdateTestRepos(t *testing.T) (local, upstream *Repo) {
	t.Helper()
	local, upstream = newTestRepo(t), newTestRepo(t)
	bare := filepath.Join(t.TempDir(), "upstream.git")
	if _, err := local.git.run(t.Context(), "", commandOptions{}, "init", "--bare", "--", bare); err != nil {
		t.Fatal(err)
	}
	putGitFile(t, local, "scratch.txt", "base\n")
	putGitFile(t, local, "shared.txt", "base\n")
	repoGit(t, local, "add", "--", "scratch.txt", "shared.txt")
	repoGit(t, local, "commit", "-m", "base")
	repoGit(t, local, "remote", "add", "upstream", bare)
	repoGit(t, local, "push", "--set-upstream", "upstream", "main:refs/heads/server")
	repoGit(t, upstream, "remote", "add", "origin", bare)
	repoGit(t, upstream, "fetch", "origin")
	repoGit(t, upstream, "switch", "-C", "main", "origin/server")
	return local, upstream
}

func pushUpdateTestUpstream(t *testing.T, repo *Repo) {
	t.Helper()
	repoGit(t, repo, "push", "origin", "main:refs/heads/server")
}
