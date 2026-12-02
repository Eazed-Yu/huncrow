package gitx

import (
	"cmp"
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestIsAncestor(t *testing.T) {
	repo := newTestRepo(t)
	first := commitEmptyBranchTest(t, repo, "first")
	second := commitEmptyBranchTest(t, repo, "second")
	for _, tt := range []struct {
		first, second string
		want          bool
		wantErr       error
	}{
		{first, "HEAD", true, nil},
		{second, first, false, nil},
		{second, "HEAD", true, nil},
		{"missing-branch", second, false, ErrUnknownRev},
		{first, strings.Repeat("1", len(first)), false, ErrUnknownRev},
	} {
		got, err := repo.IsAncestor(t.Context(), tt.first, tt.second)
		if got != tt.want || !errors.Is(err, tt.wantErr) {
			t.Errorf("IsAncestor(%q, %q) = %v, %v, want %v, %v", tt.first, tt.second, got, err, tt.want, tt.wantErr)
		}
		var exit *exec.ExitError
		if tt.wantErr != nil && !errors.As(err, &exit) {
			t.Errorf("IsAncestor(%q, %q) lost the Git error: %v", tt.first, tt.second, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := repo.IsAncestor(ctx, first, second); got || !errors.Is(err, context.Canceled) {
		t.Errorf("IsAncestor after cancellation = %v, %v, want false, context.Canceled", got, err)
	}
}

func TestCompareRefs(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	putGitFile(t, repo, "old name.txt", "file will be renamed\n")
	repoGit(t, repo, "add", "--all")
	base := commitEmptyBranchTest(t, repo, "base")
	repoGit(t, repo, "branch", "feature")

	putGitFile(t, repo, "main-only.txt", "not included in the merge-base diff\n")
	repoGit(t, repo, "add", "--all")
	main := commitEmptyBranchTest(t, repo, "main change")
	repoGit(t, repo, "switch", "feature")
	repoGit(t, repo, "mv", "old name.txt", "new name.txt")
	repo.git.Env = append(repo.git.Env, "GIT_COMMITTER_DATE=2024-04-07T11:10:05+08:00")
	renamed := commitEmptyBranchTest(t, repo, "rename the file")
	putGitFile(t, repo, "feature.txt", "new file\n")
	repoGit(t, repo, "add", "--all")
	repo.git.Env = append(repo.git.Env, "GIT_COMMITTER_DATE=2024-04-06T11:10:05+08:00")
	feature := commitEmptyBranchTest(t, repo, "feature change")
	repoGit(t, repo, "tag", "-a", "-m", "compare via tag", "feature-tip", feature)

	wantFiles := []CommitFile{
		{Path: "feature.txt", Status: 'A'},
		{Path: "new name.txt", OrigPath: "old name.txt", Status: 'R'},
	}
	got, err := repo.CompareRefs(ctx, "refs/heads/main", "feature-tip", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.OnlyA) != 1 || got.OnlyA[0].Hash != main || !slices.Equal(got.OnlyA[0].Parents, []string{base}) {
		t.Fatalf("only main = %+v", got.OnlyA)
	}
	if len(got.OnlyB) != 2 || got.OnlyB[0].Hash != feature || !got.OnlyB[0].IsHead ||
		got.OnlyB[1].Hash != renamed || got.OnlyB[1].Subject != "rename the file" {
		t.Fatalf("only feature in topological order = %+v", got.OnlyB)
	}
	assertFiles := func(got []CommitFile) {
		t.Helper()
		slices.SortFunc(got, func(a, b CommitFile) int {
			return cmp.Compare(a.Path, b.Path)
		})
		if !slices.Equal(got, wantFiles) {
			t.Fatalf("merge-base diff = %+v, want %+v", got, wantFiles)
		}
	}
	assertFiles(got.Files)

	for _, limit := range []int{1, 0} {
		limited, err := repo.CompareRefs(ctx, "main", "feature", limit)
		if err != nil || len(limited.OnlyA) != limit || len(limited.OnlyB) != limit {
			t.Fatalf("limited comparison (%d) = %+v, %v", limit, limited, err)
		}
		assertFiles(limited.Files)
	}
	if _, err := repo.CompareRefs(ctx, "main..feature", "feature", 2); err == nil {
		t.Fatal("CompareRefs accepted a revision range as one ref")
	}
	if _, err := repo.CompareRefs(ctx, "main", "HEAD^{tree}", 2); err == nil {
		t.Fatal("CompareRefs accepted a tree as one ref")
	}
}
