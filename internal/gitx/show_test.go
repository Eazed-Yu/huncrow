package gitx

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestShowRawBlob(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	repoGit(t, repo, "config", "core.autocrlf", "false")
	names := []string{"中文 文件.bin", "-leading"}
	if runtime.GOOS != "windows" {
		names = append(names, "line\nwith\ttab", ":(glob)*")
	}
	committed := []byte{0, 'a', '\r', '\n', 0xff}
	staged := []byte{'s', 0, 'g', '\n', 0xfe}
	for _, name := range names {
		putGitFile(t, repo, name, string(committed))
	}
	if err := repo.Stage(ctx, names...); err != nil {
		t.Fatal(err)
	}
	if err := repo.Commit(ctx, "files", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		putGitFile(t, repo, name, string(staged))
	}
	if err := repo.Stage(ctx, names...); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		putGitFile(t, repo, name, "unstaged")
		for _, tt := range []struct {
			rev  string
			want []byte
		}{{rev: "HEAD", want: committed}, {want: staged}} {
			got, err := repo.Show(ctx, tt.rev, name)
			if err != nil || !bytes.Equal(got, tt.want) {
				t.Errorf("Show(%q, %q) = %x, %v, want %x", tt.rev, name, got, err, tt.want)
			}
			if _, err := repo.Show(ctx, tt.rev, "missing"); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("Show(%q, missing) = %v, want fs.ErrNotExist", tt.rev, err)
			}
		}
	}
	for _, rev := range []string{"does-not-exist", "--name-only"} {
		if _, err := repo.Show(ctx, rev, names[0]); err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Show(%q, %q) = %v, want revision error", rev, names[0], err)
		}
	}
}

func TestShowMissingBlobKeepsGitError(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	putGitFile(t, repo, "tracked", "a blob")
	if err := repo.Stage(ctx, "tracked"); err != nil {
		t.Fatal(err)
	}
	if err := repo.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	oid := strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "HEAD:tracked")))
	object := filepath.Join(repo.GitDir(), "objects", oid[:2], oid[2:])
	if err := os.Remove(object); err != nil {
		t.Fatal(err)
	}
	for _, rev := range []string{"HEAD", ""} {
		if _, err := repo.Show(ctx, rev, "tracked"); err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Show(%q, tracked) = %v, want missing object error", rev, err)
		}
	}
}

func TestShowUnbornAndUnmerged(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	if _, err := repo.Show(ctx, "HEAD", "tracked"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Show with unborn HEAD = %v, want fs.ErrNotExist", err)
	}

	putGitFile(t, repo, "tracked", "a blob")
	if err := repo.Stage(ctx, "tracked"); err != nil {
		t.Fatal(err)
	}
	oid := strings.TrimSpace(string(repoGit(t, repo, "rev-parse", ":tracked")))
	stages := "0 " + strings.Repeat("0", len(oid)) + "\ttracked\n100644 " + oid + " 2\ttracked\n"
	if _, err := repo.runWith(ctx, commandOptions{stdin: strings.NewReader(stages)}, "update-index", "--index-info"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Show(ctx, "", "tracked"); !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "unmerged") {
		t.Fatalf("Show with unmerged index = %v, want missing stage zero", err)
	}
}
