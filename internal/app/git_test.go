package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/gitx"
)

func TestMarkOf(t *testing.T) {
	for _, tc := range []struct {
		f      gitx.FileStatus
		kind   markKind
		letter string
	}{
		{gitx.FileStatus{Index: '.', Worktree: 'M'}, markModified, "M"},
		{gitx.FileStatus{Index: 'M', Worktree: '.'}, markModified, "M"},
		{gitx.FileStatus{Index: 'A', Worktree: 'M'}, markAdded, "A"},
		{gitx.FileStatus{Index: '.', Worktree: 'D'}, markDeleted, "D"},
		{gitx.FileStatus{Index: 'D', Worktree: '.'}, markDeleted, "D"},
		{gitx.FileStatus{Index: 'R', Worktree: 'M', OrigPath: "old"}, markModified, "R"},
		{gitx.FileStatus{Index: '?', Worktree: '?'}, markAdded, "U"},
		{gitx.FileStatus{Index: 'U', Worktree: 'U', Conflict: true}, markConflict, "!"},
	} {
		if got := markOf(tc.f); got.kind != tc.kind || got.letter != tc.letter {
			t.Errorf("markOf(%+v) = %+v; want %v %q", tc.f, got, tc.kind, tc.letter)
		}
	}
}

func TestCheckOf(t *testing.T) {
	for _, tc := range []struct {
		f    gitx.FileStatus
		want ui.CheckState
	}{
		{gitx.FileStatus{Index: '.', Worktree: 'M'}, ui.CheckOff},
		{gitx.FileStatus{Index: 'M', Worktree: '.'}, ui.CheckOn},
		{gitx.FileStatus{Index: 'M', Worktree: 'M'}, ui.CheckMixed},
		{gitx.FileStatus{Index: '?', Worktree: '?'}, ui.CheckOff},
		{gitx.FileStatus{Index: 'U', Worktree: 'U', Conflict: true}, ui.CheckOff},
	} {
		if got := checkOf(tc.f); got != tc.want {
			t.Errorf("checkOf(%+v) = %v; want %v", tc.f, got, tc.want)
		}
	}
}

func TestIndexStatusGroupsAndMarks(t *testing.T) {
	root := filepath.FromSlash("/w/repo")
	w := &Workbench{}
	g := &w.git
	g.wsRoot, g.real, g.sub = root, root, "."
	g.status.Files = []gitx.FileStatus{
		{Path: "z.txt", Index: '?', Worktree: '?'},
		{Path: "src/a.go", Index: 'M', Worktree: '.'},
		{Path: "src/b.go", Index: '.', Worktree: 'M'},
		{Path: "src/new.go", Index: 'A', Worktree: '.'},
		{Path: "c.go", Index: 'U', Worktree: 'U', Conflict: true},
	}
	w.indexStatus()
	var order []string
	for _, r := range g.rows {
		if r.group != "" {
			order = append(order, "#"+r.group)
		} else {
			order = append(order, r.file.Path)
		}
	}
	// The groups' titles are localized: compare where they are only.
	want := []string{"#", "c.go", "#", "src/a.go", "src/b.go", "src/new.go", "#", "z.txt"}
	for i := range order {
		if order[i][0] == '#' {
			order[i] = "#"
		}
	}
	if fmt.Sprint(order) != fmt.Sprint(want) {
		t.Fatalf("rows = %v; want %v", order, want)
	}
	if g.staged != 2 || g.tracked != 3 || g.conflicts != 1 {
		t.Errorf("staged, tracked, conflicts = %d, %d, %d; want 2, 3, 1", g.staged, g.tracked, g.conflicts)
	}
	if m := g.marks[filepath.Join(root, "src", "b.go")]; m.letter != "M" {
		t.Errorf("mark of src/b.go = %+v", m)
	}
	if k := g.dirs[filepath.Join(root, "src")]; k != markModified {
		t.Errorf("mark of src = %v; want modified (mixed changes)", k)
	}
	if _, ok := g.dirs[root]; ok {
		t.Error("the root folder has a mark")
	}
	if g.allStaged() {
		t.Error("allStaged with unstaged changes")
	}
}

func TestRepoPaths(t *testing.T) {
	ws := filepath.FromSlash("/tmp/repo/sub")
	real := filepath.FromSlash("/private/tmp/repo")
	g := &gitState{wsRoot: ws, real: real, sub: "sub", repo: &gitx.Repo{}}
	if got, want := g.absPath("sub/a/b.go"), filepath.Join(ws, "a", "b.go"); got != want {
		t.Errorf("absPath in the folder = %q; want %q", got, want)
	}
	if got, want := g.absPath("top.go"), filepath.Join(real, "top.go"); got != want {
		t.Errorf("absPath outside the folder = %q; want %q", got, want)
	}
	if rel, ok := g.relPath(filepath.Join(ws, "a", "b.go")); !ok || rel != "sub/a/b.go" {
		t.Errorf("relPath = %q, %v; want sub/a/b.go", rel, ok)
	}
	if rel, ok := g.relPath(filepath.Join(real, "top.go")); !ok || rel != "top.go" {
		t.Errorf("relPath of the real root = %q, %v; want top.go", rel, ok)
	}
	if _, ok := g.relPath(filepath.FromSlash("/elsewhere/x.go")); ok {
		t.Error("relPath outside the repository")
	}
}

func TestGitMessage(t *testing.T) {
	err := fmt.Errorf("gitx: %s: %w", "fatal: not possible to fast-forward\nhint: try merging", errors.New("exit status 128"))
	if got := gitMessage(err); got != "fatal: not possible to fast-forward\nhint: try merging" {
		t.Errorf("gitMessage = %q", got)
	}
	if got := shortMessage(err); got != "fatal: not possible to fast-forward" {
		t.Errorf("shortMessage = %q", got)
	}
}

func TestShellLine(t *testing.T) {
	argv := []string{"/usr/bin/git", "-C", "/my repo", "push", "--set-upstream", "origin", "it's"}
	if got, want := shellLine(argv, "darwin"), `/usr/bin/git -C '/my repo' push --set-upstream origin 'it'\''s'`; got != want {
		t.Errorf("shellLine = %s; want %s", got, want)
	}
	if got, want := shellLine([]string{"git", "C:\\a b"}, "windows"), `git "C:\a b"`; got != want {
		t.Errorf("shellLine on Windows = %s; want %s", got, want)
	}
}

func TestBadgeCount(t *testing.T) {
	for n, want := range map[int]string{1: "1", 99: "99", 100: "99+", 2500: "99+"} {
		if got := badgeCount(n); got != want {
			t.Errorf("badgeCount(%d) = %q; want %q", n, got, want)
		}
	}
}

func TestBlobText(t *testing.T) {
	if s, ok := blobText([]byte("\xef\xbb\xbfa\r\nb\n")); !ok || s != "a\nb\n" {
		t.Errorf("blobText = %q, %v", s, ok)
	}
	if _, ok := blobText([]byte("a\x00b")); ok {
		t.Error("blobText of binary bytes")
	}
	if _, ok := blobText([]byte{0xff, 0xfe, 'a'}); ok {
		t.Error("blobText of bytes not UTF-8")
	}
}

func TestLineChanged(t *testing.T) {
	hunks := []gitx.Hunk{
		{Kind: gitx.Modified, Start: 2, Count: 2},
		{Kind: gitx.Deleted, Start: 10, Count: 0},
	}
	for line, want := range map[int]bool{1: false, 2: true, 3: true, 4: false, 9: true, 10: true, 11: false} {
		if got := lineChanged(hunks, line); got != want {
			t.Errorf("lineChanged(%d) = %v; want %v", line, got, want)
		}
	}
}

func TestHunkAt(t *testing.T) {
	hunks := []editor.DiffHunk{{NewStart: 2, NewEnd: 4}, {NewStart: 8, NewEnd: 8}, {NewStart: 12, NewEnd: 13}}
	for line, want := range map[int]int{0: 0, 3: 0, 4: 1, 8: 1, 9: 2, 20: 2} {
		if got := hunkAt(hunks, line); got != want {
			t.Errorf("hunkAt(%d) = %d; want %d", line, got, want)
		}
	}
	if got := hunkAt(nil, 3); got != -1 {
		t.Errorf("hunkAt of no hunks = %d; want -1", got)
	}
}
