package gitx

import (
	"strings"
	"testing"
)

func TestConflictVersionsLabels(t *testing.T) {
	for _, operation := range []string{"merge", "merge-commit", "rebase", "rebase-apply", "cherry-pick", "revert"} {
		t.Run(operation, func(t *testing.T) {
			testConflictLabels(t, operation)
		})
	}
}

func testConflictLabels(t *testing.T, operation string) {
	t.Helper()
	repo, fixture := newOperationFixture(t)
	oursLabel, theirsLabel := "HEAD", ""
	base, ours, theirs := "common first\n", "main first\n", "topic first\n"
	switch operation {
	case "merge":
		failOperationGit(t, repo, "merge", "topic")
		theirsLabel = "topic"
	case "merge-commit":
		failOperationGit(t, repo, "merge", fixture.second)
		theirsLabel = shortOperationTestRef(t, repo, fixture.second)
	case "rebase", "rebase-apply":
		repoGit(t, repo, "checkout", "topic")
		backend := "--merge"
		if operation == "rebase-apply" {
			backend = "--whitespace=nowarn"
		}
		failOperationGit(t, repo, "rebase", backend, "main")
		oursLabel = shortOperationTestRef(t, repo, fixture.onto)
		theirsLabel = shortOperationTestRef(t, repo, fixture.first) + " topic first"
	case "cherry-pick", "revert":
		failOperationGit(t, repo, operation, fixture.first)
		theirsLabel = shortOperationTestRef(t, repo, fixture.first) + " topic first"
		if operation == "revert" {
			base, theirs = theirs, base
		}
	}
	const name = "first.txt"
	versions, err := repo.ConflictVersions(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	if versions.OursLabel != oursLabel || versions.TheirsLabel != theirsLabel {
		t.Fatalf("labels = %q / %q, want %q / %q", versions.OursLabel, versions.TheirsLabel, oursLabel, theirsLabel)
	}
	if string(versions.Base) != base || string(versions.Ours) != ours || string(versions.Theirs) != theirs ||
		!versions.InWorktree || !hasConflictMarkers(versions.Worktree) {
		t.Fatalf("unexpected conflict stages: base %q, ours %q, theirs %q, worktree %q",
			versions.Base, versions.Ours, versions.Theirs, versions.Worktree)
	}
	if err := repo.ResolveTheirs(t.Context(), name); err != nil {
		t.Fatal(err)
	}
	checkConflictTestStagedText(t, repo, name, theirs)
}

func TestConflictResolveSymlinkSide(t *testing.T) {
	repo := newTestRepo(t)
	repoGit(t, repo, "config", "core.symlinks", "false")
	objects := conflictTestObjects(t, repo)
	objects[2].mode = "120000"
	const name = "link"
	setConflictTestStages(t, repo, name, objects, 1, 2, 3)
	if err := repo.ResolveOurs(t.Context(), name); err != nil {
		t.Fatal(err)
	}
	checkConflictTestResolution(t, repo, name, objects[2], conflictTestText[2])
	if got := strings.TrimSpace(string(repoGit(t, repo, "status", "--porcelain", "--", name))); got != "A  link" {
		t.Fatalf("symlink checkout staged with worktree changes: %q", got)
	}
}
