package gitx

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

var conflictTestText = [4]string{"", "base version\n", "ours version\n", ""}

func TestConflictResolveSides(t *testing.T) {
	for _, side := range []struct {
		name  string
		stage int
	}{{"ours", 2}, {"theirs", 3}} {
		t.Run(side.name, func(t *testing.T) {
			testConflictResolveSide(t, side.stage)
		})
	}
}

func testConflictResolveSide(t *testing.T, stage int) {
	t.Helper()
	repo := newTestRepo(t)
	repoGit(t, repo, "config", "core.filemode", "false")
	putGitFile(t, repo, "conflict1", "neighbor\n")
	repoGit(t, repo, "add", "--", "conflict1")
	objects := conflictTestObjects(t, repo)
	var paths []string
	wantObjects := make(map[string]fileObject)
	wantKinds := make(map[string]ConflictKind)
	for _, test := range []struct {
		name   string
		kind   ConflictKind
		stages []int
	}{
		{"conflict[1]", BothModified, []int{1, 2, 3}},
		{"AA", BothAdded, []int{2, 3}},
		{"DU", DeletedByUs, []int{1, 3}},
		{"UD", DeletedByThem, []int{1, 2}},
		{"AU", AddedByUs, []int{2}},
		{"UA", AddedByThem, []int{3}},
		{"DD", BothDeleted, []int{1}},
	} {
		setConflictTestStages(t, repo, test.name, objects, test.stages...)
		paths = append(paths, test.name)
		wantKinds[test.name] = test.kind
		if slices.Contains(test.stages, stage) {
			wantObjects[test.name] = objects[stage]
		}
		if test.kind != BothDeleted {
			putGitFile(t, repo, test.name, "working file\n")
		}
		checkConflictTestVersions(t, repo, test.name, test.stages, test.kind != BothDeleted)
	}
	for _, file := range readGitStatus(t, repo).Files {
		if want, ok := wantKinds[file.Path]; ok && file.Conflict && file.ConflictKind == want {
			delete(wantKinds, file.Path)
		}
	}
	if len(wantKinds) != 0 {
		t.Fatalf("missing conflict kinds: %v", wantKinds)
	}
	resolve := repo.ResolveOurs
	if stage == 3 {
		resolve = repo.ResolveTheirs
	}
	if err := resolve(t.Context(), append(paths, paths[0])...); err != nil {
		t.Fatal(err)
	}
	for _, name := range paths {
		checkConflictTestResolution(t, repo, name, wantObjects[name], conflictTestText[stage])
	}
	if got := readConflictTestFile(t, repo, "conflict1"); got != "neighbor\n" {
		t.Fatalf("literal path changed its neighbor: %q", got)
	}
}

func checkConflictTestVersions(t *testing.T, repo *Repo, name string, stages []int, inWorktree bool) {
	t.Helper()
	versions, err := repo.ConflictVersions(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	if versions.InWorktree != inWorktree || (versions.Worktree != nil) != inWorktree ||
		inWorktree && string(versions.Worktree) != "working file\n" {
		t.Fatalf("%s worktree = %q, present %v", name, versions.Worktree, versions.InWorktree)
	}
	presence := [4]bool{false, versions.InBase, versions.InOurs, versions.InTheirs}
	content := [4][]byte{nil, versions.Base, versions.Ours, versions.Theirs}
	for stage := 1; stage <= 3; stage++ {
		present := slices.Contains(stages, stage)
		if presence[stage] != present || (content[stage] != nil) != present ||
			present && string(content[stage]) != conflictTestText[stage] {
			t.Errorf("%s stage %d = %q, present %v", name, stage, content[stage], presence[stage])
		}
	}
}

func checkConflictTestResolution(t *testing.T, repo *Repo, name string, want fileObject, text string) {
	t.Helper()
	entry := repoGit(t, repo, "--literal-pathspecs", "ls-files", "--stage", "--", name)
	if want.oid == "" {
		if _, err := os.Lstat(filepath.Join(repo.Root(), name)); !errors.Is(err, os.ErrNotExist) || len(entry) != 0 {
			t.Fatalf("%s deletion left index %q or worktree file (stat: %v)", name, entry, err)
		}
		return
	}
	if wantEntry := fmt.Sprintf("%s %s 0\t%s\n", want.mode, want.oid, name); string(entry) != wantEntry {
		t.Fatalf("%s staged index = %q, want %q", name, entry, wantEntry)
	}
	if got := readConflictTestFile(t, repo, name); got != text {
		t.Fatalf("%s worktree = %q, want %q", name, got, text)
	}
}

func TestConflictResolveContent(t *testing.T) {
	repo := newTestRepo(t)
	objects := conflictTestObjects(t, repo)
	setConflictTestStages(t, repo, "edited", objects, 1, 2, 3)
	putGitFile(t, repo, "edited", "original\n")
	path := filepath.Join(repo.Root(), "edited")
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o751); err != nil {
			t.Fatal(err)
		}
	}
	before := repoGit(t, repo, "ls-files", "--unmerged")
	marked := []byte("resolved except for\n>>>>>>> theirs\n")
	if err := repo.Resolve(t.Context(), "edited", marked, false); !errors.Is(err, ErrMarkers) || !strings.Contains(err.Error(), "edited") {
		t.Fatalf("Resolve with leftover marker = %v", err)
	}
	if got := readConflictTestFile(t, repo, "edited"); got != "original\n" ||
		string(repoGit(t, repo, "ls-files", "--unmerged")) != string(before) {
		t.Fatalf("failed Resolve touched worktree or index: %q", got)
	}
	clean := "heading\n=======\nresolved\n"
	if err := repo.Resolve(t.Context(), "edited", []byte(clean), false); err != nil {
		t.Fatal(err)
	}
	checkConflictTestStagedText(t, repo, "edited", clean)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o751 {
		t.Fatalf("Resolve changed permissions to %o", info.Mode().Perm())
	}
	setConflictTestStages(t, repo, "missing/nested", objects, 1, 2)
	if err := repo.Resolve(t.Context(), "missing/nested", marked, true); err != nil {
		t.Fatal(err)
	}
	checkConflictTestStagedText(t, repo, "missing/nested", string(marked))
}

func TestConflictMarkResolvedBatch(t *testing.T) {
	repo := newTestRepo(t)
	objects := conflictTestObjects(t, repo)
	content := map[string]string{
		"clean": "resolved\n", "complete": "<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> topic\n",
		"incomplete": "<<<<<<< HEAD\nours\n",
	}
	for name, body := range content {
		setConflictTestStages(t, repo, name, objects, 1, 2, 3)
		putGitFile(t, repo, name, body)
	}
	setConflictTestStages(t, repo, "removed", objects, 1, 2)
	paths := []string{"clean", "complete", "incomplete", "removed"}
	before := repoGit(t, repo, "ls-files", "--unmerged")
	err := repo.MarkResolved(t.Context(), false, paths...)
	if !errors.Is(err, ErrMarkers) || !strings.Contains(err.Error(), `"complete"`) ||
		!strings.Contains(err.Error(), `"incomplete"`) || strings.Contains(err.Error(), `"clean"`) {
		t.Fatalf("MarkResolved with markers = %v", err)
	}
	if got := repoGit(t, repo, "ls-files", "--unmerged"); string(got) != string(before) {
		t.Fatalf("MarkResolved staged part of the invalid batch: %q", got)
	}
	if err := repo.MarkResolved(t.Context(), false, paths[0]); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkResolved(t.Context(), true, paths[1:]...); err != nil {
		t.Fatal(err)
	}
	for name, body := range content {
		checkConflictTestStagedText(t, repo, name, body)
	}
	checkConflictTestResolution(t, repo, "removed", fileObject{}, "")
}

func TestConflictRejectsUnrelatedPaths(t *testing.T) {
	repo := newTestRepo(t)
	objects := conflictTestObjects(t, repo)
	setConflictTestStages(t, repo, "target", objects, 1, 2, 3)
	putGitFile(t, repo, "target", "untouched\n")
	putGitFile(t, repo, "clean", "unrelated\n")
	repoGit(t, repo, "add", "--", "clean")
	for _, name := range []string{"clean", ".git/config", "../outside", "target/"} {
		if err := repo.ResolveOurs(t.Context(), "target", name); err == nil {
			t.Fatalf("ResolveOurs accepted %q", name)
		}
		if got := readConflictTestFile(t, repo, "target"); got != "untouched\n" {
			t.Fatalf("invalid batch modified target: %q", got)
		}
	}
	setConflictTestStages(t, repo, "nested/file", objects, 1, 2, 3)
	if err := os.Mkdir(filepath.Join(repo.Root(), "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	putGitFile(t, repo, "nested/.git", "nested worktree\n")
	if _, err := repo.ConflictVersions(t.Context(), "nested/file"); !errors.Is(err, errNonLineFile) {
		t.Fatalf("ConflictVersions inside nested worktree = %v", err)
	}
}

func conflictTestObjects(t *testing.T, repo *Repo) (objects [4]fileObject) {
	t.Helper()
	for stage, mode := range [4]string{"", "100644", "100755", "100644"} {
		if stage == 0 {
			continue
		}
		opts := commandOptions{stdin: strings.NewReader(conflictTestText[stage])}
		out, err := repo.runWith(t.Context(), opts, "hash-object", "-w", "--stdin")
		if err != nil {
			t.Fatal(err)
		}
		objects[stage] = fileObject{mode: mode, oid: strings.TrimSpace(string(out))}
	}
	return objects
}

func setConflictTestStages(t *testing.T, repo *Repo, name string, objects [4]fileObject, stages ...int) {
	t.Helper()
	var input strings.Builder
	for _, stage := range stages {
		object := objects[stage]
		fmt.Fprintf(&input, "%s %s %d\t%s\x00", object.mode, object.oid, stage, name)
	}
	opts := commandOptions{stdin: strings.NewReader(input.String())}
	if _, err := repo.runWith(t.Context(), opts, "update-index", "-z", "--index-info"); err != nil {
		t.Fatal(err)
	}
}

func checkConflictTestStagedText(t *testing.T, repo *Repo, name, want string) {
	t.Helper()
	staged, err := repo.Show(t.Context(), "", name)
	if err != nil || string(staged) != want {
		t.Fatalf("%s staged = %q, %v, want %q", name, staged, err, want)
	}
	if got := readConflictTestFile(t, repo, name); got != want {
		t.Fatalf("%s worktree = %q, want %q", name, got, want)
	}
}

func readConflictTestFile(t *testing.T, repo *Repo, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo.Root(), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
