package vscodeimport

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReadWorkspaceMissing(t *testing.T) {
	root := t.TempDir()
	assertEmpty := func(root string) {
		t.Helper()
		got, err := ReadWorkspace(root, "linux")
		if err != nil || got.TerminalEnv != nil || got.PythonInterpreter != "" {
			t.Errorf("ReadWorkspace(%q) = %+v, %v, want zero Workspace", root, got, err)
		}
	}
	assertEmpty(filepath.Join(root, "missing"))
	assertEmpty(root)
	makeSourceDir(t, filepath.Join(root, ".vscode"))
	assertEmpty(root)
}

func TestReadWorkspaceJSONC(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".vscode", "settings.json")
	writeSourceFixture(t, path, "\xef\xbb\xbf"+`{
		// Use the platform's environment and keep env substitutions for the terminal.
		"terminal.integrated.env.osx": {
			"ENV": "mac", "PATH": "${workspaceFolder}/bin:${env:PATH}",
			"NULL": null, "NUMBER": 1, "BAD=NAME": "bad", "NUL": "\u0000",
		},
		"terminal.integrated.env.linux": {"ENV": "linux"},
		"terminal.integrated.env.windows": {"ENV": "win"},
		"python.defaultInterpreterPath": "${workspaceFolder}/venv/../bin/python",
		"python.pythonPath": "ignored",
	}`)
	for goos, want := range map[string]map[string]string{
		"darwin":  {"ENV": "mac", "PATH": root + "/bin:${env:PATH}"},
		"linux":   {"ENV": "linux"},
		"windows": {"ENV": "win"},
		"freebsd": nil,
	} {
		t.Run(goos, func(t *testing.T) {
			got, err := ReadWorkspace(root, goos)
			if err != nil || !maps.Equal(got.TerminalEnv, want) || (got.TerminalEnv == nil) != (want == nil) {
				t.Fatalf("ReadWorkspace environment = %v, %v, want %v", got.TerminalEnv, err, want)
			}
			if want := filepath.Join(root, "bin", "python"); got.PythonInterpreter != want {
				t.Errorf("PythonInterpreter = %q, want %q", got.PythonInterpreter, want)
			}
		})
	}
}

func TestReadWorkspaceInterpreter(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, tc := range []struct{ name, raw, want string }{
		{"old key", `{"python.pythonPath":"venv/./bin/python"}`, filepath.Join(root, "venv", "bin", "python")},
		{"empty preferred", `{"python.defaultInterpreterPath":"","python.pythonPath":"../python"}`, filepath.Join(root, "..", "python")},
		{"non-string preferred", `{"python.defaultInterpreterPath":1,"python.pythonPath":"python"}`, filepath.Join(root, "python")},
		{"home", `{"python.defaultInterpreterPath":"~/tools/../bin/python"}`, filepath.Join(home, "bin", "python")},
		{"no string", `{"python.defaultInterpreterPath":null,"python.pythonPath":false}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeSourceFixture(t, filepath.Join(root, ".vscode", "settings.json"), tc.raw)
			got, err := ReadWorkspace(root, "linux")
			if err != nil || got.PythonInterpreter != tc.want || got.TerminalEnv != nil {
				t.Errorf("ReadWorkspace = %+v, %v; want interpreter %q", got, err, tc.want)
			}
		})
	}
}

func TestReadWorkspaceRejectsLinks(t *testing.T) {
	for _, tc := range []struct{ name, at, target, fixture string }{
		{"directory link", ".vscode", "actual", "actual/settings.json"},
		{"file link", ".vscode/settings.json", "actual.json", ".vscode/actual.json"},
		{"dangling link", ".vscode/settings.json", "missing.json", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, tc.at)
			makeSourceDir(t, filepath.Dir(path))
			if tc.fixture != "" {
				writeSourceFixture(t, filepath.Join(root, tc.fixture), `{}`)
			}
			if err := os.Symlink(tc.target, path); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("cannot create symlinks: %v", err)
				}
				t.Fatal(err)
			}
			assertWorkspaceSettingsError(t, root)
		})
	}
}

func TestReadWorkspaceAllowsRootLink(t *testing.T) {
	actual := t.TempDir()
	root := filepath.Join(t.TempDir(), "workspace")
	writeSourceFixture(t, filepath.Join(actual, ".vscode", "settings.json"), `{"python.defaultInterpreterPath":"bin/python"}`)
	if err := os.Symlink(actual, root); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create symlinks: %v", err)
		}
		t.Fatal(err)
	}
	got, err := ReadWorkspace(root, "linux")
	if want := filepath.Join(root, "bin", "python"); err != nil || got.PythonInterpreter != want {
		t.Errorf("ReadWorkspace = %+v, %v, want interpreter %q", got, err, want)
	}
}

func TestReadWorkspaceRejectsNonRegularAndMalformed(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".vscode")
	path := filepath.Join(dir, "settings.json")
	assertWorkspaceSettingsError(t, "relative")
	writeSourceFixture(t, dir, `{}`)
	assertWorkspaceSettingsError(t, root)
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	makeSourceDir(t, path)
	assertWorkspaceSettingsError(t, root)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	writeSourceFixture(t, path, `{"python.defaultInterpreterPath":`)
	assertWorkspaceSettingsError(t, root)
}

func TestReadWorkspaceSizeLimit(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".vscode", "settings.json")
	data := "{}" + strings.Repeat(" ", (1<<20)-2)
	writeSourceFixture(t, path, data)
	if _, err := ReadWorkspace(root, "linux"); err != nil {
		t.Fatalf("exactly 1 MiB: %v", err)
	}
	writeSourceFixture(t, path, data+" ")
	if err := assertWorkspaceSettingsError(t, root); !strings.Contains(err.Error(), "exceeds 1 MiB") {
		t.Errorf("size limit error = %v", err)
	}
}

func assertWorkspaceSettingsError(t *testing.T, root string) error {
	t.Helper()
	got, err := ReadWorkspace(root, "linux")
	var pathErr *fs.PathError
	if got.TerminalEnv != nil || got.PythonInterpreter != "" || !errors.As(err, &pathErr) || pathErr.Path != filepath.Join(root, ".vscode", "settings.json") {
		t.Fatalf("ReadWorkspace(%q) = %+v, %v, want the settings file error", root, got, err)
	}
	return err
}
