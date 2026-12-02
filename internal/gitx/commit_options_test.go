package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCommitSignArgument(t *testing.T) {
	for _, sign := range []bool{false, true} {
		want := []string{"commit", "-F", "-"}
		if sign {
			want = append(want, "-S")
		}
		if got := commitArgs(CommitOptions{Sign: sign}); !slices.Equal(got, want) {
			t.Fatalf("commitArgs(Sign: %t) = %q, want %q", sign, got, want)
		}
	}
}

func TestCommitAuthorDateAndNoVerify(t *testing.T) {
	repo := newTestRepo(t)
	for _, name := range []string{"pre-commit", "commit-msg"} {
		hook := filepath.Join(repo.GitDir(), "hooks", name)
		body := "#!/bin/sh\necho hook-stdout\necho hook-stderr >&2\nexit 1\n"
		if err := os.WriteFile(hook, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	date := time.Date(2024, 9, 12, 9, 28, 0, 0, time.FixedZone("test", 8*60*60))
	options := CommitOptions{AllowEmpty: true, Author: "Other Author <other@example.test>", Date: date}
	err := repo.Commit(t.Context(), "with hook", options)
	if err == nil || errors.Is(err, ErrNoIdentity) ||
		!strings.Contains(err.Error(), "hook-stdout") || !strings.Contains(err.Error(), "hook-stderr") {
		t.Fatalf("Commit with failing hook = %v", err)
	}

	options.NoVerify = true
	if err := repo.Commit(t.Context(), "skip both hooks", options); err != nil {
		t.Fatal(err)
	}
	got := repoGit(t, repo, "log", "-1", "--format=%an <%ae>%n%aI%n%cn <%ce>")
	want := "Other Author <other@example.test>\n2024-09-12T09:28:00+08:00\nGitx Author <gitx@example.test>\n"
	if string(got) != want {
		t.Fatalf("commit identity and date = %q, want %q", got, want)
	}
}

func TestCommitReportsMissingIdentity(t *testing.T) {
	repo := newTestRepo(t)
	repoGit(t, repo, "config", "--unset", "user.name")
	repoGit(t, repo, "config", "--unset", "user.email")
	repoGit(t, repo, "config", "user.useConfigOnly", "true")
	for _, author := range []string{"", "Other Author <other@example.test>"} {
		err := repo.Commit(t.Context(), "missing identity", CommitOptions{AllowEmpty: true, Author: author})
		if !errors.Is(err, ErrNoIdentity) || !strings.Contains(err.Error(), "Please tell me who you are") {
			t.Fatalf("Commit(Author: %q) = %v, want ErrNoIdentity and Git diagnostic", author, err)
		}
	}
}
