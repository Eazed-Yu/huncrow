package gitx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Licoy/huncrow/internal/fsutil"
)

func TestRepoRel(t *testing.T) {
	repo := newTestRepo(t)
	root := repo.Root()
	subdir := filepath.Join(root, "src")
	if err := os.Mkdir(subdir, 0o755); err != nil {
		t.Fatal(err)
	}
	putGitFile(t, repo, "src/file", "content")
	opened, err := repo.git.Open(subdir)
	if err != nil {
		t.Fatal(err)
	}
	sep := string(filepath.Separator)
	for _, test := range []struct {
		name, path, want string
	}{
		{"root", root, "."},
		{"subdirectory", subdir, "src"},
		{"existing file", filepath.Join(subdir, "file"), "src/file"},
		{"missing file", filepath.Join(subdir, "missing"), "src/missing"},
		{"missing parent", filepath.Join(subdir, "missing", "file"), "src/missing/file"},
		{"missing before parent traversal", subdir + sep + "missing" + sep + ".." + sep + "file", "src/file"},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertRepoRel(t, opened, test.path, test.want, nil)
		})
	}
	for _, path := range []string{
		t.TempDir(),
		root + "-other" + sep + "file",
		root + sep + ".." + sep + "outside",
		"src/file",
	} {
		assertRepoRel(t, opened, path, "", ErrOutsideRepo)
	}
	if _, err := opened.Rel(filepath.Join(subdir, "file", "child")); err == nil || errors.Is(err, ErrOutsideRepo) {
		t.Errorf("Rel for a file used as a directory = %v, want filesystem error", err)
	}
}

func TestRepoRelSymlinks(t *testing.T) {
	repo := newTestRepo(t)
	root := repo.Root()
	inside := filepath.Join(root, "src")
	outside := filepath.Join(t.TempDir(), "deep")
	alias := filepath.Join(t.TempDir(), "alias")
	for _, dir := range []string{inside, outside} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, link := range []struct{ path, target string }{
		{filepath.Join(root, "inside"), inside},
		{filepath.Join(root, "outside"), outside},
		{filepath.Join(root, "dangling"), filepath.Join(outside, "absent")},
		{alias, root},
	} {
		if err := os.Symlink(link.target, link.path); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlinks unavailable: %v", err)
			}
			t.Fatal(err)
		}
	}
	putGitFile(t, repo, "src/file", "content")
	sep := string(filepath.Separator)
	assertRepoRel(t, repo, filepath.Join(root, "inside", "file"), "src/file", nil)
	assertRepoRel(t, repo, filepath.Join(root, "inside", "missing", "file"), "src/missing/file", nil)
	assertRepoRel(t, repo, alias, ".", nil)
	assertRepoRel(t, repo, filepath.Join(alias, "missing", "file"), "missing/file", nil)
	assertRepoRel(t, repo, filepath.Join(root, "outside", "missing"), "", ErrOutsideRepo)
	assertRepoRel(t, repo, root+sep+"outside"+sep+".."+sep+"missing", "", ErrOutsideRepo)
	assertRepoRel(t, repo, root+sep+"missing"+sep+".."+sep+"outside"+sep+"missing", "", ErrOutsideRepo)
	assertRepoRel(t, repo, filepath.Join(root, "dangling", "file"), "", fs.ErrNotExist)
	if got, err := repo.Abs("inside/file"); err != nil || got != filepath.Join(root, "inside", "file") {
		t.Errorf("lexical Abs(inside/file) = %q, %v", got, err)
	}
}

func TestRepoRelCaseVariant(t *testing.T) {
	repo := newTestRepo(t)
	parent := filepath.Dir(repo.Root())
	variant := filepath.Join(parent, strings.ToUpper(filepath.Base(repo.Root())))
	insensitive, err := fsutil.CaseInsensitiveFS(parent)
	if err != nil {
		t.Fatal(err)
	}
	if insensitive && fsutil.EqualPath(repo.Root(), variant) {
		assertRepoRel(t, repo, filepath.Join(variant, "missing"), "missing", nil)
		return
	}
	if !insensitive {
		if err := os.Mkdir(variant, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	assertRepoRel(t, repo, filepath.Join(variant, "missing"), "", ErrOutsideRepo)
}

func TestRepoRelDarwinTempAlias(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("requires the macOS /tmp alias")
	}
	t.Setenv("TMPDIR", "/tmp")
	repo := newTestRepo(t)
	dir := strings.TrimPrefix(repo.Root(), "/private")
	if !strings.HasPrefix(dir, "/tmp/") {
		t.Fatalf("repo root %q is outside /tmp", repo.Root())
	}
	for _, root := range []string{dir, "/private" + dir} {
		assertRepoRel(t, repo, root, ".", nil)
		assertRepoRel(t, repo, filepath.Join(root, "missing", "file"), "missing/file", nil)
	}
}

func assertRepoRel(t *testing.T, repo *Repo, path, want string, wantErr error) {
	t.Helper()
	if got, err := repo.Rel(path); got != want || !errors.Is(err, wantErr) {
		t.Errorf("Rel(%q) = %q, %v, want %q, %v", path, got, err, want, wantErr)
	}
}

func TestRepoAbs(t *testing.T) {
	repo := newTestRepo(t)
	for _, rel := range []string{".", "src/file", "src/.gitignore", "src/file..txt"} {
		want := filepath.Join(repo.Root(), filepath.FromSlash(rel))
		if got, err := repo.Abs(rel); err != nil || got != want {
			t.Errorf("Abs(%q) = %q, %v, want %q", rel, got, err, want)
		}
	}
	invalid := []string{
		"", "..", "../outside", "src/../file", repo.Root(), "/outside", "//host/share/file",
		"C:/absolute", "C:relative", ".git", ".git/config", "src/.GIT/config",
		`src\file`, `..\outside`, `\\host\share\file`,
	}
	if runtime.GOOS == "windows" {
		invalid = append(invalid, ".git./config", "src/.git /config", "git~1/config", "src/.. /file")
	}
	for _, rel := range invalid {
		if got, err := repo.Abs(rel); got != "" || !errors.Is(err, ErrOutsideRepo) {
			t.Errorf("Abs(%q) = %q, %v, want empty path and ErrOutsideRepo", rel, got, err)
		}
	}
}
