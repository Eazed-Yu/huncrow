package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Licoy/huncrow/internal/lsp"
	"github.com/Licoy/huncrow/locales"
)

func writeWorkspaceSettings(t *testing.T, root, data string) {
	t.Helper()
	dir := filepath.Join(root, ".vscode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTerminalWorkspaceEnvironment(t *testing.T) {
	root, malformed := t.TempDir(), t.TempDir()
	writeWorkspaceSettings(t, root, `{"terminal.integrated.env.osx":{"SHARED":"project","VSCODE_PYENV_ENV":"project-venv"}}`)
	writeWorkspaceSettings(t, malformed, "{")
	env := terminalEnvironment{dir: root, version: "test", goos: "darwin", user: map[string]string{
		"SHARED": "user", "USER_ONLY": "${env:BASE_VALUE}",
	}}
	cases := []struct {
		name, root, shared    string
		trusted, ignore, fail bool
	}{
		{name: "trusted", root: root, trusted: true, shared: "project"},
		{name: "restricted", root: root, shared: "user", ignore: true},
		{name: "standalone", shared: "user"},
		{name: "broken workspace settings", root: malformed, trusted: true, shared: "user", fail: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			project, ignored, err := readTerminalWorkspaceEnv(tc.root, env.goos, tc.trusted)
			if ignored != tc.ignore || (err != nil) != tc.fail {
				t.Fatalf("ignored = %v, read error = %v, want ignored = %v, read failed = %v", ignored, err, tc.ignore, tc.fail)
			}
			got := env.resolve([]string{"BASE_VALUE=base"}, project)
			if !slices.Contains(got, "SHARED="+tc.shared) || !slices.Contains(got, "USER_ONLY=base") {
				t.Fatalf("terminal environment = %v, want SHARED=%s and USER_ONLY=base", got, tc.shared)
			}
			if have := slices.Contains(got, "VSCODE_PYENV_ENV=project-venv"); have != (tc.name == "trusted") {
				t.Errorf("project-only variable present = %v", have)
			}
			if tc.fail {
				w := &Workbench{}
				w.reportTerminalWorkspaceEnv(tc.root, ignored, err)
				lines := w.output.lines(outputApp)
				path := filepath.Join(tc.root, ".vscode", "settings.json")
				if len(lines) != 1 || !lines[0].err || !strings.Contains(lines[0].text, path) {
					t.Errorf("Output app logs = %+v, want a read error for %s", lines, path)
				}
			}
		})
	}
}

func TestTerminalWorkspaceEnvNoticeOncePerRoot(t *testing.T) {
	w := &Workbench{}
	for range 2 {
		root := t.TempDir()
		writeWorkspaceSettings(t, root, `{"terminal.integrated.env.osx":{"VSCODE_PYENV_ENV":"project-venv"}}`)
		for range 2 {
			project, ignored, err := readTerminalWorkspaceEnv(root, "darwin", false)
			if err != nil || len(project) > 0 || !ignored {
				t.Fatalf("restricted read = %v, %v, %v", project, ignored, err)
			}
			w.reportTerminalWorkspaceEnv(root, ignored, err)
		}
	}
	lines := w.output.lines(outputApp)
	if len(lines) != 2 {
		t.Fatalf("Output app has %d notices, want 2", len(lines))
	}
	for _, line := range lines {
		if line.text != locales.TerminalWorkspaceEnvIgnored() || line.err {
			t.Errorf("unexpected notice: %+v", line)
		}
	}
}

func TestLSPWorkspaceConfiguration(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceSettings(t, root, `{"python.defaultInterpreterPath":"${workspaceFolder}/.venv/bin/python"}`)
	raw, err := readLSPWorkspaceConfiguration(root, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, ".venv", "bin", "python")
	if py := got["python"]; len(got) != 1 || len(py) != 2 || py["pythonPath"] != want || py["defaultInterpreterPath"] != want {
		t.Fatalf("configuration = %s, want both Python keys to use %q", raw, want)
	}
	writeWorkspaceSettings(t, root, `{}`)
	if raw, err := readLSPWorkspaceConfiguration(root, "darwin"); err != nil || raw != nil {
		t.Errorf("configuration without an interpreter = %s, %v, want nil", raw, err)
	}
}

func TestLSPWorkspaceConfigurationDiscardsStaleResults(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceSettings(t, root, `{"python.defaultInterpreterPath":".venv/bin/python"}`)
	raw, err := readLSPWorkspaceConfiguration(root, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	mgr := lsp.NewManager(root, nil, []lsp.ServerSpec{})
	t.Cleanup(func() {
		if err := mgr.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	w := &Workbench{lsp: lspState{mgr: mgr, gen: 2, settingsGen: 3}}
	for _, result := range []lspWorkspaceSettings{
		{lspGen: 1, readGen: 3, root: root, configuration: raw},
		{lspGen: 2, readGen: 2, root: root, configuration: raw},
	} {
		w.applyLSPWorkspaceSettings(result)
		if w.lsp.settingsLoaded || w.lsp.hasConfiguration {
			t.Fatalf("applied stale workspace configuration from generation %d / %d", result.lspGen, result.readGen)
		}
	}

	w.applyLSPWorkspaceSettings(lspWorkspaceSettings{lspGen: 2, readGen: 3, root: root})
	if !w.lsp.settingsLoaded || w.lsp.hasConfiguration {
		t.Fatal("missing interpreter blocked startup or set a configuration")
	}
	w.lsp.settingsGen++
	w.applyLSPWorkspaceSettings(lspWorkspaceSettings{lspGen: 2, readGen: 4, root: root, configuration: raw})
	if !w.lsp.hasConfiguration {
		t.Fatal("current workspace configuration was discarded")
	}
	w.lsp.settingsGen++
	w.applyLSPWorkspaceSettings(lspWorkspaceSettings{lspGen: 2, readGen: 5, root: root})
	if w.lsp.hasConfiguration {
		t.Fatal("reload retained the removed interpreter")
	}
}
