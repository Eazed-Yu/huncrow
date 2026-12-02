package gitx

import (
	"strings"
	"testing"
)

func TestGitIdentity(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	repoGit(t, repo, "config", "--unset", "user.name")
	repoGit(t, repo, "config", "--unset", "user.email")
	if got, err := repo.Identity(ctx); got != (Identity{}) || err != nil {
		t.Fatalf("unset Identity = %+v, %v", got, err)
	}

	global := Identity{Name: "全局作者", Email: "global@example.test"}
	if err := repo.SetIdentity(ctx, global, true); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.Identity(ctx); got != global || err != nil {
		t.Fatalf("global Identity = %+v, %v, want %+v", got, err, global)
	}
	repoGit(t, repo, "config", "--local", "--add", "user.name", "duplicate one")
	repoGit(t, repo, "config", "--local", "--add", "user.name", "duplicate two")
	local := Identity{Name: "--本地作者", Email: "local@example.test"}
	if err := repo.SetIdentity(ctx, local, false); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.Identity(ctx); got != local || err != nil {
		t.Fatalf("local Identity = %+v, %v, want %+v", got, err, local)
	}
	if got := repoGit(t, repo, "config", "--local", "--get-all", "user.name"); string(got) != local.Name+"\n" {
		t.Fatalf("local user.name values = %q", got)
	}
	if got := repoGit(t, repo, "config", "--global", "--get", "user.email"); string(got) != global.Email+"\n" {
		t.Fatalf("global user.email = %q, want %q", got, global.Email)
	}

	if err := repo.SetIdentity(ctx, Identity{Name: "new name", Email: "invalid\x00email"}, false); err == nil {
		t.Fatal("SetIdentity accepted NUL in email")
	}
	if got, err := repo.Identity(ctx); got != local || err != nil {
		t.Fatalf("Identity after failed validation = %+v, %v, want %+v", got, err, local)
	}
}

func TestSetIdentityRestoresNameWhenEmailWriteFails(t *testing.T) {
	// Exceed the process argument limit on macOS, Linux, and Windows so
	// launching the email command fails after the valid name is written.
	id := Identity{Name: "new author", Email: strings.Repeat("x", 4<<20)}
	for _, test := range []struct {
		name  string
		names []string
	}{
		{name: "unset"},
		{name: "empty", names: []string{""}},
		{name: "multiple", names: []string{"previous\nauthor", "--another author"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := newTestRepo(t)
			repoGit(t, repo, "config", "--local", "--unset-all", "user.name")
			putGitFile(t, repo, ".git/identity.inc", "[user]\nname = inherited author\n")
			repoGit(t, repo, "config", "--local", "--add", "include.path", "identity.inc")
			for _, name := range test.names {
				repoGit(t, repo, "config", "--local", "--add", "--", "user.name", name)
			}

			err := repo.SetIdentity(t.Context(), id, false)
			if err == nil || !strings.Contains(err.Error(), "set user.email:") {
				t.Fatalf("SetIdentity = %v, want email write error", err)
			}

			out, err := repo.run(t.Context(), "config", "--local", "--no-includes", "--null", "--get-all", "user.name")
			if len(test.names) == 0 {
				if !hasExitCode(err, 1) || len(out) != 0 {
					t.Fatalf("user.name = %q, %v, want unset", out, err)
				}
			} else if want := strings.Join(test.names, "\x00") + "\x00"; err != nil || string(out) != want {
				t.Fatalf("user.name = %q, %v, want %q", out, err, want)
			}
			if got := repoGit(t, repo, "config", "--local", "--get", "user.email"); string(got) != "gitx@example.test\n" {
				t.Fatalf("user.email = %q, want unchanged", got)
			}
		})
	}
}

func TestGitSigningConfigured(t *testing.T) {
	repo := newTestRepo(t)
	repoGit(t, repo, "config", "--unset", "commit.gpgsign")
	check := func(wantDefault, wantAvailable bool) {
		t.Helper()
		byDefault, available, err := repo.SigningConfigured(t.Context())
		if byDefault != wantDefault || available != wantAvailable || err != nil {
			t.Fatalf("SigningConfigured = %t, %t, %v, want %t, %t", byDefault, available, err, wantDefault, wantAvailable)
		}
	}
	check(false, false)

	repoGit(t, repo, "config", "commit.gpgsign", "yes")
	check(true, false)
	repoGit(t, repo, "config", "user.signingkey", "example-key-id")
	check(true, true)
	repoGit(t, repo, "config", "--unset", "user.signingkey")
	repoGit(t, repo, "config", "commit.gpgsign", "no")
	repoGit(t, repo, "config", "gpg.format", "ssh")
	check(false, true)
	repoGit(t, repo, "config", "gpg.format", "invalid")
	check(false, false)

	repoGit(t, repo, "config", "commit.gpgsign", "invalid")
	if _, _, err := repo.SigningConfigured(t.Context()); err == nil || !strings.Contains(err.Error(), "commit.gpgsign") {
		t.Fatalf("SigningConfigured with invalid boolean = %v", err)
	}
}
