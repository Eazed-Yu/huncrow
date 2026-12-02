package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Licoy/huncrow/internal/gitx"
)

func TestGitComparisonReadsBothTipsAndRefreshesRefs(t *testing.T) {
	bin, err := gitx.Detect(os.Environ(), "")
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command(bin.Path, append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	git("init", "-q")
	git("symbolic-ref", "HEAD", "refs/heads/main")
	write("old.txt", "renamed file content\n")
	write("deleted.txt", "deleted on topic\n")
	git("add", ".")
	git("commit", "-qm", "base")
	git("checkout", "-qb", "topic")
	git("mv", "old.txt", "renamed.txt")
	git("rm", "deleted.txt")
	write("added.txt", "added on topic\n")
	git("add", ".")
	git("commit", "-qm", "topic")
	git("checkout", "-q", "main")
	write("left.txt", "added on main only\n")
	git("add", ".")
	git("commit", "-qm", "main")

	repo, err := bin.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	const target = "refs/heads/topic"
	initial := readGitComparison(ctx, repo, "HEAD", target, gitComparisonResult{})
	if initial.err != nil || initial.commitErr != nil || initial.fileErr != nil {
		t.Fatalf("initial comparison errors: %v, %v, %v", initial.err, initial.commitErr, initial.fileErr)
	}
	if len(initial.commits.OnlyA) != 1 || len(initial.commits.OnlyB) != 1 {
		t.Fatalf("want one unique commit per side, got %+v", initial.commits)
	}
	want := map[string]struct {
		status      byte
		left, right string
	}{
		"added.txt":   {'A', "", "added on topic\n"},
		"deleted.txt": {'D', "deleted on topic\n", ""},
		"left.txt":    {'D', "added on main only\n", ""},
		"renamed.txt": {'R', "renamed file content\n", "renamed file content\n"},
	}
	if len(initial.files) != len(want) {
		t.Fatalf("files = %+v, want differences from both tips", initial.files)
	}
	read := func(rev, path string) string {
		t.Helper()
		if path == "" {
			return ""
		}
		data, err := repo.Show(ctx, rev, path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, f := range initial.files {
		left, right := revisionDiffPaths(f.Path, f.OrigPath, f.Status)
		expected, found := want[f.Path]
		if !found || f.Status != expected.status || read(initial.left, left) != expected.left || read(initial.right, right) != expected.right {
			t.Errorf("wrong diff sides for %+v, paths %q and %q", f, left, right)
		}
	}
	ancestor := readGitComparison(ctx, repo, "HEAD", "HEAD^", gitComparisonResult{})
	if ancestor.err != nil || ancestor.commitErr != nil || ancestor.fileErr != nil || len(ancestor.commits.OnlyB) != 0 ||
		len(ancestor.files) != 1 || ancestor.files[0].Path != "left.txt" || ancestor.files[0].Status != 'D' {
		t.Fatalf("a comparison with an ancestor must include files unique to HEAD: %+v", ancestor)
	}

	git("branch", "-f", "topic", "HEAD")
	current := readGitComparison(ctx, repo, "HEAD", target, initial)
	if current.right != current.left || current.right == initial.right || len(current.files) != 0 {
		t.Fatalf("live comparison did not follow moved target: %+v", current)
	}
	git("checkout", "-q", "--detach", "HEAD^")
	detached := readGitComparison(ctx, repo, "HEAD", target, current)
	if detached.left == current.left || detached.right != current.right || len(detached.files) != 1 {
		t.Fatalf("live comparison did not follow moved HEAD: %+v", detached)
	}
	snapshot := readGitComparison(ctx, repo, initial.left, initial.right, gitComparisonResult{})
	if snapshot.left != initial.left || snapshot.right != initial.right || len(snapshot.files) != len(initial.files) {
		t.Fatalf("comparison of pinned hashes changed: %+v", snapshot)
	}
}
