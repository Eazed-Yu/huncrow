package gitx

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
)

func TestMergeOptions(t *testing.T) {
	for _, tt := range []struct {
		name    string
		options MergeOptions
	}{
		{"no-ff", MergeOptions{NoFF: true, Message: "merge from the app"}},
		{"ff-only", MergeOptions{FFOnly: true}},
		{"squash", MergeOptions{Squash: true}},
		{"no-commit", MergeOptions{NoFF: true, NoCommit: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := newTestRepo(t)
			base := commitEmptyBranchTest(t, repo, "base")
			repoGit(t, repo, "switch", "-c", "feature")
			feature := commitIntegrationFile(t, repo, "feature.txt", "feature\n", "feature commit")
			repoGit(t, repo, "switch", "main")
			if tt.options.FFOnly {
				base = commitIntegrationFile(t, repo, "local.txt", "local\n", "divergence")
			}
			repoGit(t, repo, "config", "core.editor", "false")
			err := repo.Merge(t.Context(), "feature", tt.options)
			if tt.options.FFOnly {
				if !errors.Is(err, ErrNotFastForward) || remoteHead(t, repo) != base {
					t.Fatalf("Merge --ff-only = %v, HEAD = %s", err, remoteHead(t, repo))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case tt.options.Squash || tt.options.NoCommit:
				status := readGitStatus(t, repo)
				if status.Head != base || status.Merging != tt.options.NoCommit || len(status.Files) != 1 ||
					status.Files[0].Path != "feature.txt" || status.Files[0].Index != 'A' {
					t.Fatalf("status after %s Merge = %+v", tt.name, status)
				}
			default:
				parents := strings.Fields(string(repoGit(t, repo, "show", "-s", "--format=%P", "HEAD")))
				if !slices.Equal(parents, []string{base, feature}) {
					t.Fatalf("merge parents = %v, want %s %s", parents, base, feature)
				}
				if got := strings.TrimSpace(string(repoGit(t, repo, "show", "-s", "--format=%s", "HEAD"))); got != tt.options.Message {
					t.Fatalf("merge message = %q, want %q", got, tt.options.Message)
				}
			}
		})
	}
}

func TestMergeConflict(t *testing.T) {
	repo := newTestRepo(t)
	commitIntegrationFile(t, repo, "conflict.txt", "base\n", "base")
	repoGit(t, repo, "switch", "-c", "feature")
	commitIntegrationFile(t, repo, "conflict.txt", "feature\n", "feature commit")
	repoGit(t, repo, "switch", "main")
	commitIntegrationFile(t, repo, "conflict.txt", "main\n", "main commit")
	if err := repo.Merge(t.Context(), "feature", MergeOptions{}); !errors.Is(err, ErrConflicts) {
		t.Fatalf("conflicting Merge = %v", err)
	}
	status := readGitStatus(t, repo)
	if !status.Merging || len(status.Files) != 1 || status.Files[0].Path != "conflict.txt" || !status.Files[0].Conflict {
		t.Fatalf("status after conflicting Merge = %+v", status)
	}
}

func TestRebaseIntegration(t *testing.T) {
	for _, checkout := range []bool{false, true} {
		name := "current"
		if checkout {
			name = "checkout-branch"
		}
		t.Run(name, func(t *testing.T) {
			repo := newTestRepo(t)
			commitEmptyBranchTest(t, repo, "base")
			repoGit(t, repo, "switch", "-c", "feature")
			oldFeature := commitIntegrationFile(t, repo, "feature.txt", "feature\n", "feature commit")
			repoGit(t, repo, "branch", "copy", oldFeature)
			repoGit(t, repo, "switch", "main")
			main := commitIntegrationFile(t, repo, "main.txt", "main\n", "main commit")
			repoGit(t, repo, "config", "rebase.updateRefs", "true")
			repoGit(t, repo, "config", "core.editor", "false")
			if checkout {
				if err := repo.RebaseBranch(t.Context(), "missing", "HEAD"); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("RebaseBranch with missing branch = %v", err)
				}
				if err := repo.RebaseBranch(t.Context(), "feature", "HEAD"); err != nil {
					t.Fatal(err)
				}
			} else {
				repoGit(t, repo, "switch", "feature")
				if err := repo.Rebase(t.Context(), "main"); err != nil {
					t.Fatal(err)
				}
			}
			if got := string(repoGit(t, repo, "symbolic-ref", "HEAD")); got != "refs/heads/feature\n" {
				t.Fatalf("HEAD after rebase = %q", got)
			}
			if got := strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "HEAD^"))); got != main {
				t.Fatalf("parent after rebase = %s, want %s", got, main)
			}
			if got := strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "refs/heads/copy"))); got != oldFeature {
				t.Fatalf("untargeted branch moved from %s to %s", oldFeature, got)
			}
		})
	}
}

func commitIntegrationFile(t *testing.T, repo *Repo, path, content, message string) string {
	t.Helper()
	putGitFile(t, repo, path, content)
	repoGit(t, repo, "add", "--", path)
	repoGit(t, repo, "commit", "-m", message)
	return remoteHead(t, repo)
}
