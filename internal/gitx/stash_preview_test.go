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

func TestStashFilesAndShow(t *testing.T) {
	modified := "中文 binary"
	untracked := "-untracked"
	if runtime.GOOS != "windows" {
		modified += "\nand\ttab"
		untracked += "\nand\ttab"
	}
	repo := stashTestRepo(t, modified, "removed", "renamed")
	ctx := t.Context()
	putGitFile(t, repo, modified, "\x00new\r\n\xff")
	repoGit(t, repo, "rm", "--", "removed")
	repoGit(t, repo, "mv", "--", "renamed", "target")
	putGitFile(t, repo, "staged addition", "addition")
	repoGit(t, repo, "add", "--", "staged addition")
	putGitFile(t, repo, untracked, "saved untracked file")
	if err := repo.StashPush(ctx, StashOptions{IncludeUntracked: true}); err != nil {
		t.Fatal(err)
	}
	want := []CommitFile{
		{Path: "removed", Status: 'D'},
		{Path: "staged addition", Status: 'A'},
		{Path: "target", OrigPath: "renamed", Status: 'R'},
		{Path: modified, Status: 'M'},
		{Path: untracked, Status: 'A'},
	}
	if files, err := repo.StashFiles(ctx, 0); err != nil || !slices.Equal(files, want) {
		t.Fatalf("stash files = %+v, %v, want %+v", files, err, want)
	}
	for _, test := range []struct {
		path          string
		before, after string
	}{
		{modified, "base " + modified + "\n", "\x00new\r\n\xff"},
		{"removed", "base removed\n", ""},
		{"renamed", "base renamed\n", ""},
		{"target", "", "base renamed\n"},
		{"staged addition", "", "addition"},
		{untracked, "", "saved untracked file"},
	} {
		before, after, err := repo.StashShow(ctx, 0, test.path)
		if err != nil || string(before) != test.before || string(after) != test.after {
			t.Errorf("StashShow(%q) = %q, %q, %v, want %q, %q", test.path, before, after, err, test.before, test.after)
		}
	}
	if _, _, err := repo.StashShow(ctx, 0, "missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("StashShow(missing) = %v", err)
	}
	if _, _, err := repo.StashShow(ctx, 0, "../outside"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("StashShow(../outside) = %v", err)
	}
	if _, err := repo.StashFiles(ctx, -1); err == nil {
		t.Error("StashFiles accepted a negative index")
	}
}

func TestStashFilesDeduplicatesUntrackedReplacement(t *testing.T) {
	repo := stashTestRepo(t, "file")
	ctx := t.Context()
	repoGit(t, repo, "rm", "--cached", "--", "file")
	putGitFile(t, repo, "file", "untracked replacement")
	if err := repo.StashPush(ctx, StashOptions{IncludeUntracked: true}); err != nil {
		t.Fatal(err)
	}
	want := []CommitFile{{Path: "file", Status: 'M'}}
	if files, err := repo.StashFiles(ctx, 0); err != nil || !slices.Equal(files, want) {
		t.Fatalf("files = %+v, %v, want %+v", files, err, want)
	}
	before, after, err := repo.StashShow(ctx, 0, "file")
	if err != nil || string(before) != "base file\n" || string(after) != "untracked replacement" {
		t.Fatalf("StashShow(file) = %q, %q, %v", before, after, err)
	}
}

func TestStashShowFileReplacedByDirectory(t *testing.T) {
	repo := stashTestRepo(t, "leaf")
	ctx := t.Context()
	path := filepath.Join(repo.Root(), "leaf")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	putGitFile(t, repo, "leaf/empty", "")
	repoGit(t, repo, "add", "--all")
	// Construct a stash with Git's tree and parent format. Older versions
	// cannot create this particular stash with their worktree update command.
	base := strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "HEAD")))
	tree := strings.TrimSpace(string(repoGit(t, repo, "write-tree")))
	index := strings.TrimSpace(string(repoGit(t, repo, "commit-tree", tree, "-p", base, "-m", "index")))
	stash := strings.TrimSpace(string(repoGit(t, repo, "commit-tree", tree, "-p", base, "-p", index, "-m", "stash")))
	repoGit(t, repo, "stash", "store", "-m", "directory replacement", stash)
	before, after, err := repo.StashShow(ctx, 0, "leaf")
	if err != nil || string(before) != "base leaf\n" || after != nil {
		t.Fatalf("StashShow(leaf) = %q, %q, %v", before, after, err)
	}
	before, after, err = repo.StashShow(ctx, 0, "leaf/empty")
	if err != nil || before != nil || after == nil || len(after) != 0 {
		t.Fatalf("StashShow(leaf/empty) = %#v, %#v, %v", before, after, err)
	}
}

func TestStashShowPreservesMissingObjectError(t *testing.T) {
	repo := stashTestRepo(t, "file")
	ctx := t.Context()
	putGitFile(t, repo, "file", "new content")
	pushStash(t, repo)
	hash := string(repoGit(t, repo, "rev-parse", "refs/stash:file"))
	hash = hash[:len(hash)-1]
	if err := os.Remove(filepath.Join(repo.GitDir(), "objects", hash[:2], hash[2:])); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.StashShow(ctx, 0, "file"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("StashShow with a missing object = %v, want command error", err)
	}
}
