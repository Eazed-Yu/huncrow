package gitx

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCommitTemplate(t *testing.T) {
	repo := newTestRepo(t)
	home := t.TempDir()
	repo.git.Env = append(repo.git.Env, "HOME="+home, "USERPROFILE="+home)
	putGitFile(t, repo, "commit template.txt", "# remove\r\n  Subject  \r\n\r\n # retain indented line")
	if err := os.WriteFile(filepath.Join(home, "home-template"), []byte("! remove\n# Keep\n\nDetails"), 0o644); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		if got, err := repo.CommitTemplate(t.Context()); got != want || err != nil {
			t.Fatalf("CommitTemplate = %q, %v, want %q", got, err, want)
		}
	}

	check("")
	repoGit(t, repo, "config", "commit.template", "commit template.txt")
	check("  Subject  \r\n\r\n # retain indented line")
	repoGit(t, repo, "config", "commit.template", "~/home-template")
	repoGit(t, repo, "config", "core.commentChar", "!")
	check("# Keep\n\nDetails")
	repoGit(t, repo, "config", "core.commentChar", "AUTO")
	check("! remove\n# Keep\n\nDetails")
	repoGit(t, repo, "config", "core.commentChar", "")
	if _, err := repo.CommitTemplate(t.Context()); err == nil {
		t.Fatal("CommitTemplate accepted an empty comment character")
	}
	repoGit(t, repo, "config", "commit.template", "missing.txt")
	check("")
	repoGit(t, repo, "config", "commit.template", ".")
	if _, err := repo.CommitTemplate(t.Context()); err == nil {
		t.Fatal("CommitTemplate accepted a directory")
	}
}

func TestRecentMessages(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	check := func(n int, want ...string) {
		t.Helper()
		if got, err := repo.RecentMessages(ctx, n); !slices.Equal(got, want) || err != nil {
			t.Fatalf("RecentMessages(%d) = %q, %v, want %q", n, got, err, want)
		}
	}
	check(4)
	repoGit(t, repo, "config", "user.email", "gitx+notes@example.test")
	commit := func(date, msg, author string) {
		t.Helper()
		repo.git.Env = append(repo.git.Env, "GIT_COMMITTER_DATE="+date)
		if err := repo.Commit(ctx, msg, CommitOptions{AllowEmpty: true, Author: author}); err != nil {
			t.Fatal(err)
		}
	}
	commit("2024-09-01T10:00:00Z", "older", "")
	commit("2024-09-02T10:00:00Z", "duplicate", "")
	commit("2024-09-03T10:00:00Z", "Subject\n\nFull body\nwith another line", "")
	repoGit(t, repo, "switch", "-c", "side")
	commit("2024-09-04T10:00:00Z", "\n duplicate  \n", "")
	commit("2024-09-05T10:00:00Z", "substring email", "Gitx Author <prefixgitx+notes@example.test>")
	commit("2024-09-06T10:00:00Z", "regex email", "Gitx Author <gitxxnotes@example.test>")
	repoGit(t, repo, "switch", "main")

	check(4, "duplicate", "Subject\n\nFull body\nwith another line", "older")
	check(1, "duplicate")
	check(0)
	repoGit(t, repo, "config", "--unset", "user.email")
	check(4)
}
