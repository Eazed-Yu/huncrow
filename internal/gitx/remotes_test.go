package gitx

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRemoteManagement(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	fetch := filepath.Join(t.TempDir(), "fetch with spaces")
	push := filepath.Join(t.TempDir(), "push")
	newFetch := filepath.Join(t.TempDir(), "updated")
	if err := repo.AddRemote(ctx, "origin", fetch); err != nil {
		t.Fatal(err)
	}
	repoGit(t, repo, "remote", "set-url", "--push", "origin", push)
	if err := repo.RenameRemote(ctx, "origin", "upstream"); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetRemoteURL(ctx, "upstream", newFetch); err != nil {
		t.Fatal(err)
	}
	remotes, err := repo.Remotes(ctx)
	if want := []Remote{{Name: "upstream", FetchURL: newFetch, PushURL: push}}; err != nil || !reflect.DeepEqual(remotes, want) {
		t.Fatalf("Remotes: got %+v, err %v, want %+v", remotes, err, want)
	}
	if err := repo.RemoveRemote(ctx, "upstream"); err != nil {
		t.Fatal(err)
	}
	if remotes, err := repo.Remotes(ctx); err != nil || len(remotes) != 0 {
		t.Fatalf("Remotes after removal: %+v, %v", remotes, err)
	}
}

func TestRemoteSingleRefPush(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	bare := filepath.Join(t.TempDir(), "remote.git")
	if _, err := repo.git.run(ctx, "", commandOptions{}, "init", "--bare", "--", bare); err != nil {
		t.Fatal(err)
	}
	if err := repo.AddRemote(ctx, "origin", bare); err != nil {
		t.Fatal(err)
	}
	repoGit(t, repo, "commit", "--allow-empty", "-m", "initial")
	repoGit(t, repo, "branch", "same")
	repoGit(t, repo, "push", "origin", "refs/heads/main", "refs/heads/same")
	repoGit(t, repo, "tag", "same")
	repoGit(t, repo, "tag", "-a", "-m", "do not send with the single tag", "other")
	repoGit(t, repo, "config", "push.followTags", "true")
	repoGit(t, repo, "config", "remote.origin.push", "+refs/heads/*:refs/heads/extra/*")
	if err := repo.PushTag(ctx, "origin", "refs/tags/same", nil); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteRemoteBranch(ctx, "origin", "refs/heads/same", nil); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"refs/tags/same", "main:other", "*", "-force"} {
		if err := repo.DeleteRemoteBranch(ctx, "origin", ref, nil); err == nil {
			t.Errorf("DeleteRemoteBranch unexpectedly accepted %q", ref)
		}
	}
	if err := repo.PushTag(ctx, "origin", "refs/heads/main", nil); err == nil {
		t.Fatal("PushTag unexpectedly accepted a branch ref")
	}
	out := repoGit(t, repo, "--git-dir="+bare, "for-each-ref", "--format=%(refname)")
	if refs := strings.TrimSpace(string(out)); refs != "refs/heads/main\nrefs/tags/same" {
		t.Fatalf("unexpected remote refs: %q", refs)
	}
}
