package gitx

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParsePorcelainStatus(t *testing.T) {
	const oid = "0123456789abcdef0123456789abcdef01234567"
	input := strings.Join([]string{
		"# branch.oid " + oid,
		"# branch.head feature/demo",
		"# branch.upstream origin/main",
		"# branch.ab +3 -12",
		"# future.header useful info",
		"1 .M N... 100644 100644 100644 abc def  文件\nwith tab\t ",
		"1 M. SC.. 160000 160000 160000 abc def module name",
		"2 R. N... 100644 100644 100644 abc def R100 new\tname",
		"old\nname",
		"2 C. N... 100644 100644 100644 abc def C85 copied",
		"source",
		"u UU N... 100644 100644 100644 100644 abc def fed conflict",
		"? :(glob)*",
		"! ignored",
		"",
	}, "\x00")
	got, err := parseStatus([]byte(input))
	want := Status{
		Branch: "feature/demo", Head: oid, Upstream: "origin/main", Ahead: 3, Behind: 12,
		Files: []FileStatus{
			{Path: " 文件\nwith tab\t ", Index: '.', Worktree: 'M'},
			{Path: "module name", Index: 'M', Worktree: '.', Submodule: true, SubmoduleState: SubmoduleState{CommitChanged: true}},
			{Path: "new\tname", OrigPath: "old\nname", Index: 'R', Worktree: '.'},
			{Path: "copied", OrigPath: "source", Index: 'C', Worktree: '.'},
			{Path: "conflict", Index: 'U', Worktree: 'U', Conflict: true},
			{Path: ":(glob)*", Index: '?', Worktree: '?'},
			{Path: "ignored", Index: '!', Worktree: '!'},
		},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("parseStatus = %+v, %v, want %+v", got, err, want)
	}
	got, err = parseStatus([]byte("# branch.oid " + oid + "\x00# branch.head (detached)\x00"))
	if err != nil || !got.Detached || got.Branch != oid[:7] || got.Head != oid {
		t.Fatalf("parseStatus detached = %+v, %v", got, err)
	}
	got, err = parseStatus([]byte("# branch.oid (initial)\x00# branch.head main\x00"))
	if err != nil || got.Head != "" || got.Branch != "main" || got.Detached {
		t.Fatalf("parseStatus unborn = %+v, %v", got, err)
	}
}

func TestParsePorcelainStatusMalformed(t *testing.T) {
	for _, record := range []string{
		"# branch.ab +not-a-number -2\x00", "# branch.ab +2 3\x00", "? incomplete",
		"1 M N... 100644 100644 100644 abc def file\x00", "u UU N...\x00", "unexpected x\x00",
		"2 R. N... 100644 100644 100644 abc def R100 name\x00",
	} {
		if _, err := parseStatus([]byte(record)); err == nil {
			t.Errorf("parseStatus(%q) succeeded", record)
		}
	}
}

func TestParseStatusSubmoduleState(t *testing.T) {
	for _, test := range []struct {
		field     string
		submodule bool
		state     SubmoduleState
	}{
		{"S..U", true, SubmoduleState{Untracked: true}},
		{"SC..", true, SubmoduleState{CommitChanged: true}},
		{"S.M.", true, SubmoduleState{Modified: true}},
		{"SCMU", true, SubmoduleState{CommitChanged: true, Modified: true, Untracked: true}},
		{"N...", false, SubmoduleState{}},
	} {
		t.Run(test.field, func(t *testing.T) {
			got, err := parseFileStatus("1 .M " + test.field + " 160000 160000 160000 abc def module")
			if err != nil || got.Submodule != test.submodule || got.SubmoduleState != test.state {
				t.Fatalf("parseFileStatus = %+v, %v, want submodule=%v state=%+v", got, err, test.submodule, test.state)
			}
		})
	}
}

func TestStatusSubmoduleState(t *testing.T) {
	repo, remote := newSubmoduleTestRepo(t)
	const path = "module name"
	repoGit(t, repo, "submodule", "add", "--", remote, path)
	repoGit(t, repo, "commit", "-m", "add submodule")
	module, err := repo.git.Open(filepath.Join(repo.Root(), path))
	if err != nil {
		t.Fatal(err)
	}
	repoGit(t, module, "checkout", "--detach", "HEAD^")
	putGitFile(t, module, "tracked.txt", "modified\n")
	putGitFile(t, module, "untracked.txt", "untracked\n")
	files := readGitStatus(t, repo).Files
	want := FileStatus{
		Path: path, Index: '.', Worktree: 'M', Submodule: true,
		SubmoduleState: SubmoduleState{CommitChanged: true, Modified: true, Untracked: true},
	}
	if len(files) != 1 || files[0] != want {
		t.Fatalf("status files = %+v, want [%+v]", files, want)
	}
}

func TestStageAndUnstageLiteralPaths(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	const path = "work[1].txt"
	putGitFile(t, repo, path, "first")
	putGitFile(t, repo, "work1.txt", "sibling")
	if err := repo.Stage(ctx); err != nil {
		t.Fatal(err)
	}
	if status := readGitStatus(t, repo); status.Head != "" || status.Branch != "main" || len(status.Files) != 2 || status.Files[0].Index != '?' {
		t.Fatalf("initial status = %+v", status)
	}
	if err := repo.Stage(ctx, path); err != nil {
		t.Fatal(err)
	}
	putGitFile(t, repo, path, "working copy")
	if err := repo.Unstage(ctx); err != nil {
		t.Fatal(err)
	}
	if status := readGitStatus(t, repo); status.Files[0] != (FileStatus{Path: path, Index: 'A', Worktree: 'M'}) || status.Files[1].Index != '?' {
		t.Fatalf("literal stage = %+v", status)
	}
	if err := repo.Unstage(ctx, path); err != nil {
		t.Fatal(err)
	}
	if status := readGitStatus(t, repo); len(status.Files) != 2 || status.Files[0].Index != '?' || status.Files[1].Index != '?' {
		t.Fatalf("unborn unstage = %+v", status)
	}
	if contents, err := os.ReadFile(filepath.Join(repo.Root(), path)); err != nil || string(contents) != "working copy" {
		t.Fatalf("working copy = %q, %v", contents, err)
	}
	if err := repo.Commit(ctx, "root", CommitOptions{AllowEmpty: true}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Stage(ctx, path); err != nil {
		t.Fatal(err)
	}
	if err := repo.Unstage(ctx, path); err != nil {
		t.Fatal(err)
	}
	if status := readGitStatus(t, repo); len(status.Files) != 2 || status.Files[0].Index != '?' || status.Files[1].Index != '?' {
		t.Fatalf("existing branch unstage = %+v", status)
	}
}

func TestStatusDetachedAndOperationMarkers(t *testing.T) {
	repo := newTestRepo(t)
	if err := repo.Commit(t.Context(), "root", CommitOptions{AllowEmpty: true}); err != nil {
		t.Fatal(err)
	}
	repoGit(t, repo, "config", "core.abbrev", "11")
	repoGit(t, repo, "checkout", "--detach")
	status := readGitStatus(t, repo)
	if !status.Detached || status.Branch != status.Head[:11] || status.Merging || status.Rebasing {
		t.Fatalf("detached status = %+v", status)
	}
	if err := os.WriteFile(filepath.Join(repo.GitDir(), "MERGE_HEAD"), []byte(status.Head+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"rebase-merge", "rebase-apply"} {
		path := filepath.Join(repo.GitDir(), marker)
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if status := readGitStatus(t, repo); !status.Merging || !status.Rebasing {
			t.Fatalf("status with %s = %+v", marker, status)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

func readGitStatus(t *testing.T, repo *Repo) Status {
	t.Helper()
	status, err := repo.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return status
}
