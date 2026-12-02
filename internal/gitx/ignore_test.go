package gitx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestIgnore(t *testing.T) {
	for _, tt := range []struct {
		name, original, want string
		exists               bool
		patterns             []string
	}{
		{
			name: "create with patterns in order", want: "dist/\napp.log\n",
			patterns: []string{"dist/", "app.log", "dist/"},
		},
		{
			name: "append new whole lines", exists: true,
			original: "# keep\ndist/\nlogs/app.log\n", want: "# keep\ndist/\nlogs/app.log\napp.log\n",
			patterns: []string{"dist/", "app.log", "app.log"},
		},
		{
			name: "add the missing final newline", exists: true,
			original: "dist/", want: "dist/\napp.log\n",
			patterns: []string{"app.log"},
		},
		{
			name: "keep CRLF and add the missing final newline", exists: true,
			original: "dist/\r\nlogs/", want: "dist/\r\nlogs/\r\n*.tmp\r\n",
			patterns: []string{"dist/", "logs/", "*.tmp"},
		},
		{
			name: "deduplication leaves existing contents as-is", exists: true,
			original: "dist/", want: "dist/", patterns: []string{"dist/", "dist/"},
		},
		{
			name: "write patterns literally", exists: true,
			original: "space\n", want: "space\n\n\\#comment\nspace \n",
			patterns: []string{"", `\#comment`, "space ", ""},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := newTestRepo(t)
			if tt.exists {
				putGitFile(t, repo, gitIgnoreName, tt.original)
			}
			for range 2 {
				if err := repo.Ignore(t.Context(), tt.patterns...); err != nil {
					t.Fatal(err)
				}
				wantWorktree(t, repo, gitIgnoreName, tt.want)
			}
		})
	}
}

func TestIgnoreRejectsInvalidPatterns(t *testing.T) {
	repo := newTestRepo(t)
	for _, pattern := range []string{"a\nb", "a\r\nb", "a\rb", "a\x00b"} {
		if err := repo.Ignore(t.Context(), "valid", pattern); err == nil {
			t.Fatalf("Ignore accepted %q", pattern)
		}
		if _, err := os.Stat(filepath.Join(repo.Root(), gitIgnoreName)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("invalid request changed the worktree: %v", err)
		}
	}
}

func TestIgnoreRejectsSymlink(t *testing.T) {
	repo := newTestRepo(t)
	outside := filepath.Join(t.TempDir(), gitIgnoreName)
	if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(repo.Root(), gitIgnoreName)
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	if err := repo.Ignore(t.Context(), "dist/"); err == nil {
		t.Fatal("Ignore accepted an external symbolic link")
	}
	if target, err := os.Readlink(link); err != nil || target != outside {
		t.Fatalf("symbolic link changed: target %q, error %v", target, err)
	}
	if contents, err := os.ReadFile(outside); err != nil || string(contents) != "outside\n" {
		t.Fatalf("outside file changed: contents %q, error %v", contents, err)
	}
}
