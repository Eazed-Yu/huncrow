package gitx

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTags(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	if tags, err := repo.Tags(ctx); len(tags) != 0 || err != nil {
		t.Fatalf("Tags in an empty repo = %+v, %v", tags, err)
	}
	repo.git.Env = append(repo.git.Env, "GIT_COMMITTER_DATE=2024-04-01T12:30:00+08:00")
	putGitFile(t, repo, "contents.txt", "tag target")
	repoGit(t, repo, "add", "--all")
	first := commitEmptyBranchTest(t, repo, "commit subject")
	if err := repo.CreateTag(ctx, "v2", "", ""); err != nil {
		t.Fatal(err)
	}
	repo.git.Env = append(repo.git.Env, "GIT_COMMITTER_DATE=2024-04-02T12:30:00+08:00")
	commitEmptyBranchTest(t, repo, "second commit")
	if err := repo.CreateTag(ctx, "v10", "HEAD~1", "release v10\n\nmore information"); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateTag(ctx, "v3", "v10", ""); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateTag(ctx, "v1", "HEAD^{tree}", ""); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateTag(ctx, "v0", "HEAD:contents.txt", "blob tag"); err != nil {
		t.Fatal(err)
	}
	repoGit(t, repo, "tag", "-a", "-m", "nested annotation", "v11", "v10")

	tags, err := repo.Tags(ctx)
	want := []Tag{
		{Name: "v11", Commit: first, Annotated: true, Subject: "nested annotation"},
		{Name: "v10", Commit: first, Annotated: true, Subject: "release v10"},
		{Name: "v3", Commit: first},
		{Name: "v2", Commit: first},
		{Name: "v1"},
		{Name: "v0", Annotated: true, Subject: "blob tag"},
	}
	if err != nil || len(tags) != len(want) {
		t.Fatalf("Tags = %+v, %v", tags, err)
	}
	commitDate := time.Date(2024, 4, 1, 4, 30, 0, 0, time.UTC)
	tagDate := commitDate.Add(24 * time.Hour)
	for i, tag := range tags {
		var date time.Time
		switch {
		case tag.Annotated:
			date = tagDate
		case tag.Commit != "":
			date = commitDate
		}
		if !tag.When.Equal(date) {
			t.Errorf("tag %q date = %s, want %s", tag.Name, tag.When, date)
		}
		tag.When = time.Time{}
		if tag != want[i] {
			t.Errorf("tag = %+v, want %+v", tag, want[i])
		}
	}
	if err := repo.DeleteTag(ctx, "v10"); err != nil {
		t.Fatal(err)
	}
	last := strings.Fields(string(repoGit(t, repo, "tag", "--list", "--sort=-v:refname")))
	if !slices.Equal(last, []string{"v11", "v3", "v2", "v1", "v0"}) {
		t.Fatalf("remaining tags = %q", last)
	}

	repoGit(t, repo, "switch", "-c", "previous")
	repoGit(t, repo, "switch", "main")
	for _, name := range []string{"main", "release/2.0-rc.1"} {
		if !repo.ValidRefName(ctx, name) {
			t.Errorf("ValidRefName(%q) = false", name)
		}
	}
	for _, name := range []string{"", "-force", "two words", "bad..name", "HEAD", "@{-1}", "trailing.lock"} {
		if repo.ValidRefName(ctx, name) {
			t.Errorf("ValidRefName(%q) = true", name)
		}
	}
}

func TestBranchAndTagCommandsRejectOptionLikeRefs(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	commitEmptyBranchTest(t, repo, "base")
	const option = "--help"
	for _, tt := range []struct {
		name string
		call func() error
	}{
		{"Checkout", func() error { return repo.Checkout(ctx, option) }},
		{"CheckoutRemote remote", func() error { return repo.CheckoutRemote(ctx, option, "new") }},
		{"CheckoutRemote branch", func() error { return repo.CheckoutRemote(ctx, "origin/main", option) }},
		{"CheckoutRevision", func() error { return repo.CheckoutRevision(ctx, option) }},
		{"SmartCheckout branch", func() error { return repo.SmartCheckout(ctx, CheckoutTarget{Branch: option}) }},
		{"SmartCheckout remote", func() error { return repo.SmartCheckout(ctx, CheckoutTarget{Branch: "new", RemoteBranch: option}) }},
		{"CreateBranch name", func() error { return repo.CreateBranch(ctx, option, "", true) }},
		{"CreateBranch from", func() error { return repo.CreateBranch(ctx, "new", option, false) }},
		{"RenameBranch old", func() error { return repo.RenameBranch(ctx, option, "new") }},
		{"RenameBranch new", func() error { return repo.RenameBranch(ctx, "main", option) }},
		{"DeleteBranch", func() error { return repo.DeleteBranch(ctx, option, true) }},
		{"SetUpstream branch", func() error { return repo.SetUpstream(ctx, option, "") }},
		{"SetUpstream upstream", func() error { return repo.SetUpstream(ctx, "main", option) }},
		{"CompareRefs a", func() error { _, err := repo.CompareRefs(ctx, option, "main", 1); return err }},
		{"CompareRefs b", func() error { _, err := repo.CompareRefs(ctx, "main", option, 1); return err }},
		{"CreateTag name", func() error { return repo.CreateTag(ctx, option, "", "") }},
		{"CreateTag revision", func() error { return repo.CreateTag(ctx, "version", option, "") }},
		{"DeleteTag", func() error { return repo.DeleteTag(ctx, option) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); err == nil || !strings.Contains(err.Error(), "invalid ref argument") {
				t.Fatalf("invalid option returned %v", err)
			}
		})
	}
}
