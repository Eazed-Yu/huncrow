package gitx

import (
	"errors"
	"reflect"
	"testing"
)

func TestRewordHeadAndAncestor(t *testing.T) {
	repo := discardTestRepo(t, "file")
	root := readLastCommit(t, repo).Hash
	next := rewriteCommitFile(t, repo, "next", "next content", "next subject")
	repoGit(t, repo, "config", "commit.cleanup", "strip")
	putGitFile(t, repo, "file", "staged version")
	repoGit(t, repo, "add", "--", "file")
	putGitFile(t, repo, "file", "worktree version")

	ctx := rewriteTestContext(t)
	const message = "rewritten title\n\n# part of the message  \n"
	if err := repo.Reword(ctx, next, message); err != nil {
		t.Fatal(err)
	}
	if got := string(repoGit(t, repo, "log", "-1", "--format=format:%B")); got != message {
		t.Fatalf("HEAD message = %q", got)
	}
	if got := string(repoGit(t, repo, "show", "HEAD:file")); got != "head file" {
		t.Fatalf("reword included staged content in HEAD: %q", got)
	}
	if got := string(repoGit(t, repo, "show", ":file")); got != "staged version" {
		t.Fatalf("reword replaced staged content: %q", got)
	}
	wantWorktree(t, repo, "file", "worktree version")

	var local *LocalChangesError
	if err := repo.Reword(ctx, root, "rewritten root"); !errors.As(err, &local) || !reflect.DeepEqual(local.Files, []string{"file"}) {
		t.Fatalf("reword ancestor with staged changes = %v", err)
	}
	if err := repo.Unstage(ctx, "file"); err != nil {
		t.Fatal(err)
	}
	if err := repo.Reword(ctx, root, "rewritten root\n"); err != nil {
		t.Fatal(err)
	}
	if got := rewriteSubjects(t, repo); got != "rewritten root\nrewritten title" {
		t.Fatalf("reword subjects = %q", got)
	}
	if got := string(repoGit(t, repo, "log", "-1", "--format=format:%B")); got != message {
		t.Fatalf("replaying descendant changed its message: %q", got)
	}
	wantWorktree(t, repo, "file", "worktree version")
	assertRebaseFilesClean(t, repo)
}

func TestFixupAndDrop(t *testing.T) {
	repo := discardTestRepo(t, "base")
	const message = "root\n\n# comment marker is content  \n"
	repoGit(t, repo, "-c", "commit.cleanup=verbatim", "commit", "--amend", "--only", "-m", message)
	root := readLastCommit(t, repo).Hash
	repoGit(t, repo, "config", "commit.cleanup", "strip")
	hashes := addRewriteCommits(t, repo, "a", "b", "c", "d")
	ctx := rewriteTestContext(t)
	if err := repo.Fixup(ctx, root, hashes[3], hashes[1]); err != nil {
		t.Fatal(err)
	}
	if got := rewriteSubjects(t, repo); got != "root\na\nc" {
		t.Fatalf("fixup subjects = %q", got)
	}
	if got := string(repoGit(t, repo, "log", "-1", "--format=format:%B", "HEAD~2")); got != message {
		t.Fatalf("fixup changed the target message: %q", got)
	}
	for _, file := range []string{"base", "a", "b", "c", "d"} {
		if file == "base" {
			wantWorktree(t, repo, file, "head base")
		} else {
			wantWorktree(t, repo, file, file)
		}
	}
	if err := repo.Drop(ctx, "HEAD~1", "HEAD"); err != nil {
		t.Fatal(err)
	}
	if got := rewriteSubjects(t, repo); got != "root" {
		t.Fatalf("drop subjects = %q", got)
	}
	for _, file := range []string{"a", "c"} {
		assertRewriteFileMissing(t, repo, file)
	}
	for _, file := range []string{"b", "d"} {
		wantWorktree(t, repo, file, file)
	}
	assertRebaseFilesClean(t, repo)
}

func TestInteractiveRebaseDefaultSquash(t *testing.T) {
	repo := discardTestRepo(t, "base")
	base := readLastCommit(t, repo).Hash
	hashes := addRewriteCommits(t, repo, "a", "b", "c", "d")
	steps := []RebaseStep{
		{Action: RebaseReword, Hash: hashes[0], Message: "renamed\n"},
		{Action: RebaseSquash, Hash: hashes[1]},
		{Action: RebaseDrop, Hash: hashes[2]},
		{Action: RebaseSquash, Hash: hashes[3]},
	}
	ctx := rewriteTestContext(t)
	if err := repo.InteractiveRebase(ctx, base, steps); err != nil {
		t.Fatal(err)
	}
	if got := string(repoGit(t, repo, "log", "-1", "--format=format:%B")); got != "renamed\n\nb\n\nd\n" {
		t.Fatalf("default squash message = %q", got)
	}
	assertRebaseFilesClean(t, repo)
}
