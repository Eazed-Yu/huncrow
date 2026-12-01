package workspace_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Licoy/huncrow/internal/workspace"
)

func TestReadme(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files []string
		dirs  []string
		want  string
	}{
		{name: "none", files: []string{"main.go", "notes.md"}, want: ""},
		{name: "markdown first", files: []string{"README", "readme.txt", "Readme.md"}, want: "Readme.md"},
		{name: "text", files: []string{"README.TXT", "main.go"}, want: "README.TXT"},
		{name: "no extension", files: []string{"README", "README.rst"}, want: "README"},
		{name: "unknown extension", files: []string{"README.go", "readme-old.md"}, want: ""},
		{name: "directory", dirs: []string{"readme.md"}, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range tc.files {
				writeWorkspaceFile(t, dir, name, "x")
			}
			for _, name := range tc.dirs {
				workspaceRequire(t, os.Mkdir(filepath.Join(dir, name), 0o700))
			}
			w, err := workspace.Open(dir, workspace.Options{})
			workspaceRequire(t, err)
			defer w.Close()
			want := ""
			if tc.want != "" {
				want = filepath.Join(w.Root(), tc.want)
			}
			if got := w.Readme(); got != want {
				t.Fatalf("Readme() = %q, want %q", got, want)
			}
		})
	}
}
