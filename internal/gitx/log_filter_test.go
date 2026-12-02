package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLogFilters(t *testing.T) {
	repo := newTestRepo(t)
	alice := "Alice [Dev] <alice@example.test>"
	bob := "Bob <bob@example.test>"
	if err := os.Mkdir(filepath.Join(repo.Root(), "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	const rel = "work/note[1].txt"
	putGitFile(t, repo, rel, "root\n")
	root := historyFixtureCommit(t, repo, "2023-01-01T12:00:00+05:30", "Core base\n\nrelease marker", alice)
	repoGit(t, repo, "tag", "-a", "-m", "base", "v1")
	repoGit(t, repo, "checkout", "-b", "topic")
	putGitFile(t, repo, "topic.txt", "feature\n")
	feature := historyFixtureCommit(t, repo, "2023-01-02T12:00:00+05:30", "Core feature", bob)
	repoGit(t, repo, "checkout", "main")
	putGitFile(t, repo, "work/note1.txt", "irrelevant\n")
	gap := historyFixtureCommit(t, repo, "2023-01-03T12:00:00+05:30", "Other work", bob)
	putGitFile(t, repo, rel, "tip\n")
	tip := historyFixtureCommit(t, repo, "2023-01-04T12:00:00+05:30", "core [Fix]", alice)

	since, _ := time.Parse(time.RFC3339, "2023-01-02T11:00:00+05:30")
	until, _ := time.Parse(time.RFC3339, "2023-01-03T13:00:00+05:30")
	for _, tt := range []struct {
		name string
		opts LogOptions
		want []string
	}{
		{"refs override scope", LogOptions{Scope: LogHead, Refs: []string{"topic", "v1"}}, []string{feature, root}},
		{"author name", LogOptions{Authors: []string{"[Dev]"}}, []string{tip, root}},
		{"author or email", LogOptions{Scope: LogHead, Authors: []string{"absent", "bob@example.test", "alice"}}, []string{tip, gap, root}},
		{"dates", LogOptions{Since: since, Until: until}, []string{gap, feature}},
		{"literal path", LogOptions{Paths: []string{rel}}, []string{tip, root}},
		{"directory path", LogOptions{Paths: []string{"work/"}}, []string{tip, gap, root}},
		{"message body", LogOptions{Text: "release marker"}, []string{root}},
		{"literal message", LogOptions{Text: "[fix]"}, []string{tip}},
		{"case sensitive", LogOptions{Text: "Core", MatchCase: true}, []string{feature, root}},
		{"extended regex", LogOptions{Text: "^CORE (feature|base)$", Regex: true}, []string{feature, root}},
		{"combined", LogOptions{Refs: []string{"main"}, Since: since, Authors: []string{"[Dev]", "Nobody"}, Paths: []string{rel}, Text: "^core", Regex: true}, []string{tip}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			page, err := repo.Log(t.Context(), tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			requireHistoryHashes(t, page.Commits, tt.want...)
		})
	}
	page, err := repo.Log(t.Context(), LogOptions{Scope: LogHead, Paths: []string{rel}, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Commits) != 1 || !page.HasMore || !slices.Equal(page.Commits[0].Parents, []string{root}) {
		t.Fatalf("expected simplified parent across the page boundary, got %+v", page)
	}
	exact, err := repo.Log(t.Context(), LogOptions{Text: strings.ToUpper(feature[:8]), Refs: []string{"main"}, Limit: 1, Skip: 10})
	if err != nil || exact.Exact == nil || exact.Exact.Hash != feature || len(exact.Commits) != 0 || exact.HasMore {
		t.Fatalf("exact lookup = %+v, %v", exact, err)
	}
	shadow := strings.Repeat("f", 40)
	if shadow == tip {
		shadow = strings.Repeat("a", 40)
	}
	repoGit(t, repo, "branch", shadow)
	ambiguous, err := repo.Log(t.Context(), LogOptions{Text: shadow})
	if err != nil || ambiguous.Exact != nil {
		t.Fatalf("hexadecimal branch masqueraded as a hash match: %+v, %v", ambiguous.Exact, err)
	}
	if _, err := repo.Log(t.Context(), LogOptions{Refs: []string{"--all"}}); !errors.Is(err, ErrUnknownRev) {
		t.Fatalf("Log flag-like ref: %v", err)
	}
	if _, err := repo.Log(t.Context(), LogOptions{Text: "(", Regex: true}); err == nil {
		t.Fatal("Log accepted malformed extended regexp")
	}
}

func TestLogFollowPathsAndPagination(t *testing.T) {
	repo := newTestRepo(t)
	old, middle, current := "old [1].txt", "middle [2].txt", "new [3].txt"
	if runtime.GOOS != "windows" {
		old, current = "original\t\"é.txt", "second\n[3].txt"
	}
	putGitFile(t, repo, old, "first\nsecond\nthird\n")
	root := historyFixtureCommit(t, repo, "", "keep root", "")
	repoGit(t, repo, "mv", "--", old, middle)
	rename1 := historyFixtureCommit(t, repo, "", "rename one", "")
	repoGit(t, repo, "mv", "--", middle, current)
	rename2 := historyFixtureCommit(t, repo, "", "rename two", "")
	putGitFile(t, repo, current, "first\nsecond\nthird\nlast\n")
	tip := historyFixtureCommit(t, repo, "", "keep tip", "")

	for _, tt := range []struct {
		name                 string
		text                 string
		skip, limit          int
		wantMore             bool
		wantHashes, wantPath []string
	}{
		{"first page", "", 0, 2, true, []string{tip, rename2}, []string{current, current}},
		{"next page", "", 2, 2, false, []string{rename1, root}, []string{middle, old}},
		{"renames omitted by text filter", "keep", 0, 2, false, []string{tip, root}, []string{current, old}},
		{"filtered next page", "keep", 1, 1, false, []string{root}, []string{old}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			page, err := repo.Log(t.Context(), LogOptions{Scope: LogHead, Paths: []string{current}, Follow: true, Text: tt.text, Skip: tt.skip, Limit: tt.limit})
			if err != nil {
				t.Fatal(err)
			}
			requireHistoryHashes(t, page.Commits, tt.wantHashes...)
			if page.HasMore != tt.wantMore {
				t.Errorf("HasMore = %v, want %v", page.HasMore, tt.wantMore)
			}
			for i, commit := range page.Commits {
				if commit.Path != tt.wantPath[i] {
					t.Errorf("commit %s path = %q, want %q", commit.Hash, commit.Path, tt.wantPath[i])
				}
			}
		})
	}
}

func TestResolveRevAndAuthors(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	if empty, err := repo.Authors(ctx, 0); err != nil || len(empty) != 0 {
		t.Fatalf("unborn authors = %+v, %v", empty, err)
	}
	putGitFile(t, repo, "base.txt", "initial\n")
	root := historyFixtureCommit(t, repo, "", "root marker", "Z. Other <other@example.test>")
	repoGit(t, repo, "tag", "-a", "-m", "annotated", "root")
	repoGit(t, repo, "tag", "blob-tag", "HEAD:base.txt")
	repoGit(t, repo, "checkout", "-b", "side")
	putGitFile(t, repo, "side.txt", "only on side\n")
	side := historyFixtureCommit(t, repo, "", "side", "")
	repoGit(t, repo, "checkout", "main")
	putGitFile(t, repo, "base.txt", "changed\n")
	tip := historyFixtureCommit(t, repo, "", "tip", "")
	for rev, want := range map[string]string{"root": root, root[:6]: root, "HEAD^": root, "side": side, "main": tip, ":/root marker": root} {
		if hash, err := repo.ResolveRev(ctx, rev); err != nil || hash != want {
			t.Errorf("ResolveRev(%q) = %s, %v; want %s", rev, hash, err, want)
		}
	}
	for _, rev := range []string{"does-not-exist", "", "--quiet", "HEAD:base.txt", "blob-tag"} {
		if _, err := repo.ResolveRev(ctx, rev); !errors.Is(err, ErrUnknownRev) {
			t.Errorf("ResolveRev(%q) = %v; want ErrUnknownRev", rev, err)
		}
	}
	authors, err := repo.Authors(ctx, 0)
	want := []Author{{Name: "Gitx Author", Email: "gitx@example.test", Commits: 2},
		{Name: "Z. Other", Email: "other@example.test", Commits: 1}}
	if err != nil || !slices.Equal(authors, want) {
		t.Fatalf("Authors = %+v, %v; want %+v", authors, err, want)
	}
	limited, err := repo.Authors(ctx, 1)
	if err != nil || !slices.Equal(limited, want[:1]) {
		t.Fatalf("limited Authors = %+v, %v", limited, err)
	}
}

func TestHistoryExcludesStashRef(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	putGitFile(t, repo, "tracked.txt", "base\n")
	base := historyFixtureCommit(t, repo, "", "base message", "")
	putGitFile(t, repo, "tracked.txt", "staged change\n")
	repoGit(t, repo, "add", "--", "tracked.txt")
	putGitFile(t, repo, "untracked.txt", "untracked change\n")
	repoGit(t, repo, "stash", "push", "-u", "-m", "local work")
	stashHashes := strings.Fields(string(repoGit(t, repo, "rev-parse", "refs/stash", "refs/stash^2", "refs/stash^3")))
	if len(stashHashes) != 3 {
		t.Fatalf("stash fixture hashes = %q; want stash, index and untracked commits", stashHashes)
	}

	t.Run("LogAll", func(t *testing.T) {
		page, err := repo.Log(t.Context(), LogOptions{Scope: LogAll})
		if err != nil {
			t.Fatal(err)
		}
		requireHistoryHashes(t, page.Commits, base)
	})

	page, err := repo.Log(ctx, LogOptions{Refs: []string{"refs/stash"}})
	if err != nil || len(page.Commits) != 4 {
		t.Fatalf("Log(refs/stash) = %+v, %v; want stash, index, untracked and base commits", page, err)
	}
	for _, hash := range append(stashHashes, base) {
		if !slices.ContainsFunc(page.Commits, func(c LogCommit) bool { return c.Hash == hash }) {
			t.Errorf("Log(refs/stash) missing commit %s", hash)
		}
	}
	for _, commit := range page.Commits {
		if commit.Hash == stashHashes[0] && len(commit.Refs) != 0 {
			t.Errorf("stash tip has ref badges: %+v", commit.Refs)
		}
	}

	wantAuthors := []Author{{Name: "Gitx Author", Email: "gitx@example.test", Commits: 1}}
	if got, err := repo.Authors(ctx, 0); err != nil || !slices.Equal(got, wantAuthors) {
		t.Errorf("Authors = %+v, %v; want %+v", got, err, wantAuthors)
	}
	if got, err := repo.RecentMessages(ctx, 10); err != nil || !slices.Equal(got, []string{"base message"}) {
		t.Errorf("RecentMessages = %q, %v; want only the base message", got, err)
	}
}

func TestLogPreservesDelimitedMetadata(t *testing.T) {
	repo := newTestRepo(t)
	const rel = "file.txt"
	const name = "Alice\x1fControl"
	const subject = "subject\x1fseparator"
	putGitFile(t, repo, rel, "content\n")
	hash := historyFixtureCommit(t, repo, "", subject, name+" <alice@example.test>")
	for _, follow := range []bool{false, true} {
		page, err := repo.Log(t.Context(), LogOptions{Paths: []string{rel}, Follow: follow})
		if err != nil {
			t.Fatal(err)
		}
		requireHistoryHashes(t, page.Commits, hash)
		if commit := page.Commits[0]; commit.Author != name || commit.Subject != subject {
			t.Errorf("Log(Follow=%v) corrupted metadata: %+v", follow, commit)
		}
	}
}

func historyFixtureCommit(t *testing.T, repo *Repo, date, message, author string) string {
	t.Helper()
	repoGit(t, repo, "add", "-A", "--")
	args := []string{"commit", "-q", "-m", message}
	if author != "" {
		args = append(args, "--author="+author)
	}
	var opts commandOptions
	if date != "" {
		opts.env = []string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}
	}
	if _, err := repo.runWith(t.Context(), opts, args...); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(repoGit(t, repo, "rev-parse", "HEAD")))
}

func requireHistoryHashes(t *testing.T, commits []LogCommit, want ...string) {
	t.Helper()
	got := make([]string, 0, len(commits))
	for _, commit := range commits {
		got = append(got, commit.Hash)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("commit hashes = %v; want %v", got, want)
	}
}
