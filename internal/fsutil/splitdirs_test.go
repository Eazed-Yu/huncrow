package fsutil

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSplitDirs(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "dir")
	file := filepath.Join(root, "file.txt")
	missing := filepath.Join(root, "missing")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	dirs, files := SplitDirs([]string{file, dir, missing, root})
	if want := []string{dir, root}; !slices.Equal(dirs, want) {
		t.Errorf("dirs = %q, want %q", dirs, want)
	}
	if want := []string{file, missing}; !slices.Equal(files, want) {
		t.Errorf("files = %q, want %q", files, want)
	}
	if dirs, files := SplitDirs(nil); dirs != nil || files != nil {
		t.Errorf("SplitDirs(nil) = %q, %q", dirs, files)
	}
}
