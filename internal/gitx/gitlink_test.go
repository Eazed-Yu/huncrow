package gitx

import (
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"runtime"
	"slices"
	"testing"
)

func TestSubmoduleCommitAt(t *testing.T) {
	repo, childRemote := newSubmoduleTestRepo(t)
	before := commitIntegrationFile(t, repo, "file.txt", "parent file\n", "before submodule")
	const path = "nested/dep[1] 中文"
	repoGit(t, repo, "submodule", "add", "--name", "dependency", "--", childRemote, path)
	withModule := commitEmptyBranchTest(t, repo, "submodule")
	recorded := submoduleTestCommit(t, repo, path, "HEAD")
	repoGit(t, repo, "-C", path, "checkout", "--detach", "HEAD^")
	repoGit(t, repo, "add", "--", path)
	updated := commitEmptyBranchTest(t, repo, "move gitlink")
	newRecorded := submoduleTestCommit(t, repo, path, "HEAD")
	repo.git.Env = append(repo.git.Env, "GIT_ICASE_PATHSPECS=1")
	for _, tt := range []struct {
		rev, path, want string
		wantErr         error
	}{
		{withModule, path, recorded, nil},
		{updated, path, newRecorded, nil},
		{before, path, "", fs.ErrNotExist},
		{updated, "nested/dep* 中文", "", fs.ErrNotExist},
		{updated, "nested", "", fs.ErrNotExist},
		{updated, "file.txt", "", fs.ErrNotExist},
		{updated, path + "/file.txt", "", fs.ErrNotExist},
		{updated, "../outside", "", ErrOutsideRepo},
	} {
		got, err := repo.SubmoduleCommitAt(t.Context(), tt.rev, tt.path)
		if got != tt.want || !errors.Is(err, tt.wantErr) {
			t.Errorf("SubmoduleCommitAt(%q, %q) = %q, %v, want %q, %v", tt.rev, tt.path, got, err, tt.want, tt.wantErr)
		}
	}
}

func TestPushCheckSubmodules(t *testing.T) {
	repo, childRemote := newSubmoduleTestRepo(t)
	parentRemote := newPushTestRemote(t, repo, "origin")
	paths := []string{"fetch first", "中文 [module]"}
	if runtime.GOOS != "windows" {
		paths = []string{"  fetch first ", "line\nbreak", "中文 [module]"}
	}
	for i, path := range paths {
		repoGit(t, repo, "submodule", "add", "--name", fmt.Sprintf("module-%d", i), "--", childRemote, path)
	}
	first := commitEmptyBranchTest(t, repo, "add submodules")
	ctx := t.Context()
	if err := repo.Push(ctx, RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		repoGit(t, repo, "-C", path, "-c", "user.name=Gitx Author", "-c", "user.email=gitx@example.test",
			"commit", "--allow-empty", "-m", "local commit")
		repoGit(t, repo, "add", "--", path)
	}
	second := commitEmptyBranchTest(t, repo, "record local submodule commits")
	o := RemoteOptions{CheckSubmodules: true}
	if got := repo.CommandLine("push", o); !slices.Contains(got, "--recurse-submodules=check") {
		t.Fatalf("CommandLine(push) = %q, want submodule check", got)
	}
	err := repo.Push(ctx, o, nil)
	var blocked *SubmoduleNotPushedError
	var exit *exec.ExitError
	if !errors.Is(err, ErrSubmoduleNotPushed) || errors.Is(err, ErrPushRejected) ||
		!errors.As(err, &blocked) || !errors.As(err, &exit) {
		t.Fatalf("Push with submodule check = %v, want typed submodule push error with underlying Git exit", err)
	}
	if !slices.Equal(blocked.Paths, paths) {
		t.Fatalf("blocked paths = %q, want %q", blocked.Paths, paths)
	}
	checkPushRemoteRef(t, repo, parentRemote, "refs/heads/main", first)
	if err := repo.Push(ctx, RemoteOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	checkPushRemoteRef(t, repo, parentRemote, "refs/heads/main", second)
}
