package vscodeimport

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSourceThemeExtensionPriority(t *testing.T) {
	userDir, extensions := t.TempDir(), t.TempDir()
	writeSourceThemeSetting(t, userDir, "Nord")
	writeSourceExtension(t, extensions, "a.match-id-2.0.0", extensionTheme{ID: "Nord", Label: "Other", Path: "themes/id.json"})
	writeSourceExtension(t, extensions, "b.match-label-1.0.0", extensionTheme{ID: "nord-id", Label: "Nord", Path: "themes/label.JSON"})
	file := filepath.Join(extensions, "b.match-label-1.0.0", "themes", "label.JSON")
	s := readSourceTheme(t, userDir, extensions)
	assertSourceThemePath(t, s, file)
	if preview := s.Preview(); !preview.ThemeAvailable || preview.ThemeLabel != "Nord" || len(preview.Problems) != 0 || s.builtinThemeID != "" {
		t.Errorf("theme Preview = %+v, builtin = %q", preview, s.builtinThemeID)
	}
}

func TestSourceThemeVersionSelection(t *testing.T) {
	for _, tc := range []struct{ older, newer string }{
		{"1.9.0", "1.10.0"},
		{"1.10.0-preview.10", "1.10.0"},
		{"1.10.0-preview.2", "1.10.0-preview.10"},
		{"1.9.0", "1.10.0-preview.1"},
	} {
		t.Run(tc.older+" to "+tc.newer, func(t *testing.T) {
			userDir, extensions := t.TempDir(), t.TempDir()
			writeSourceThemeSetting(t, userDir, "test-theme")
			for _, version := range []string{tc.newer, tc.older} {
				writeSourceExtension(t, extensions, "test.theme-"+version, extensionTheme{ID: "test-theme", Label: "Test Theme", Path: "theme.json"})
			}
			s := readSourceTheme(t, userDir, extensions)
			assertSourceThemePath(t, s, filepath.Join(extensions, "test.theme-"+tc.newer, "theme.json"))
		})
	}
}

func TestSourceThemeRemovedInNewestVersion(t *testing.T) {
	userDir, extensions := t.TempDir(), t.TempDir()
	writeSourceThemeSetting(t, userDir, "Obsolete")
	writeSourceExtension(t, extensions, "test.theme-1.1.0", extensionTheme{Label: "Obsolete", Path: "old-theme.json"})
	writeSourceExtension(t, extensions, "test.theme-1.2.0", extensionTheme{Label: "Renamed", Path: "theme.json"})
	if s := readSourceTheme(t, userDir, extensions); s.Preview().ThemeAvailable || s.Preview().ThemeLabel != "Obsolete" {
		t.Errorf("theme Preview = %+v", s.Preview())
	}
}

func TestSourceBuiltinTheme(t *testing.T) {
	for _, tc := range []struct{ label, id string }{
		{"Solarized Dark", "solarized"}, {"Solarized Light", "solarized"}, {"Quiet Light", "quiet-light"},
		{"Dracula", "dracula"}, {"One Dark Pro", "one"}, {"GitHub Dark Default", "github"}, {"GitHub Light High Contrast", "github"},
		{"Tokyo Night Storm", "tokyo-night"}, {"Catppuccin Macchiato", "catppuccin"}, {"Nord", "nord"},
		{"Gruvbox Dark Hard", "gruvbox"}, {"Night Owl", "night-owl"}, {"Ayu Mirage", "ayu"}, {"Rosé Pine Moon", "rose-pine"},
		{"Kanagawa", "kanagawa"}, {"Everforest Dark", "everforest"}, {"Vitesse Light", "vitesse"}, {"Monokai Pro (Filter Spectrum)", "monokai-pro"},
		{"Default Dark Modern", ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			userDir := t.TempDir()
			writeSourceThemeSetting(t, userDir, tc.label)
			s := readSourceTheme(t, userDir, filepath.Join(userDir, "missing-extensions"))
			if s.Preview().ThemeAvailable != (tc.id != "") || s.Preview().ThemeLabel != tc.label || s.builtinThemeID != tc.id {
				t.Errorf("theme Preview = %+v, builtin = %q, want %q", s.Preview(), s.builtinThemeID, tc.id)
			}
		})
	}
}

func TestSourceThemeExtensionProblems(t *testing.T) {
	userDir, extensions := t.TempDir(), t.TempDir()
	writeSourceThemeSetting(t, userDir, "Dracula")
	writeSourceFixture(t, filepath.Join(extensions, "a.bad-1.0.0", "package.json"), `{"contributes": ]}`)
	writeSourceThemeManifest(t, extensions, "b.missing-1.0.0", extensionTheme{Label: "Dracula", Path: "missing.json"})
	writeSourceExtension(t, extensions, "c.unsupported-1.0.0", extensionTheme{Label: "Dracula", Path: "theme.tmTheme"})
	writeSourceThemeManifest(t, extensions, "d.escape-1.0.0", extensionTheme{Label: "Dracula", Path: "../theme.json"})
	s := readSourceTheme(t, userDir, extensions)
	if !s.Preview().ThemeAvailable || s.builtinThemeID != "dracula" || s.themePath != "" {
		t.Errorf("theme Preview = %+v, builtin = %q, path = %q", s.Preview(), s.builtinThemeID, s.themePath)
	}
	problems := s.Preview().Problems
	if len(problems) != 4 {
		t.Fatalf("Problems = %v, want 4", problems)
	}
	for i, name := range []string{"a.bad-1.0.0", "b.missing-1.0.0", "c.unsupported-1.0.0", "d.escape-1.0.0"} {
		if !strings.HasPrefix(problems[i], "extensions/"+name+"/package.json: ") || strings.Contains(problems[i], extensions) {
			t.Errorf("Problem = %q, want relative location for %s", problems[i], name)
		}
	}
}

func TestSourceThemeRejectsSymlinkEscape(t *testing.T) {
	userDir, extensions, outside := t.TempDir(), t.TempDir(), t.TempDir()
	writeSourceThemeSetting(t, userDir, "Outside")
	writeSourceThemeManifest(t, extensions, "test.theme-1.0.0", extensionTheme{Label: "Outside", Path: "linked.json"})
	file := filepath.Join(outside, "theme.json")
	writeSourceFixture(t, file, `{}`)
	if err := os.Symlink(file, filepath.Join(extensions, "test.theme-1.0.0", "linked.json")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create symlinks: %v", err)
		}
		t.Fatal(err)
	}
	s := readSourceTheme(t, userDir, extensions)
	if p := s.Preview(); p.ThemeAvailable || len(p.Problems) != 1 || !strings.Contains(p.Problems[0], "outside the root") {
		t.Errorf("theme Preview = %+v", p)
	}
}

func TestSourceThemeInvalidSetting(t *testing.T) {
	userDir := t.TempDir()
	writeSourceFixture(t, filepath.Join(userDir, "settings.json"), `{"workbench.colorTheme":null}`)
	s := readSourceTheme(t, userDir, "")
	if p := s.Preview(); p.ThemeAvailable || len(p.Problems) != 1 || !strings.Contains(p.Problems[0], "workbench.colorTheme") {
		t.Errorf("theme Preview = %+v", p)
	}
}

func readSourceTheme(t *testing.T, userDir, extensions string) *Source {
	t.Helper()
	s, err := Read(t.Context(), Install{UserDir: userDir, ExtensionsDir: extensions}, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func writeSourceThemeSetting(t *testing.T, userDir, label string) {
	t.Helper()
	data, err := json.Marshal(map[string]string{"workbench.colorTheme": label})
	if err != nil {
		t.Fatal(err)
	}
	writeSourceFixture(t, filepath.Join(userDir, "settings.json"), string(data))
}

func writeSourceExtension(t *testing.T, extensions, name string, theme extensionTheme) {
	t.Helper()
	writeSourceThemeManifest(t, extensions, name, theme)
	writeSourceFixture(t, filepath.Join(extensions, name, theme.Path), `{}`)
}

func writeSourceThemeManifest(t *testing.T, extensions, name string, theme extensionTheme) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"contributes": map[string][]extensionTheme{"themes": {theme}}})
	if err != nil {
		t.Fatal(err)
	}
	writeSourceFixture(t, filepath.Join(extensions, name, "package.json"), string(data))
}

func assertSourceThemePath(t *testing.T, s *Source, want string) {
	t.Helper()
	want, err := filepath.EvalSymlinks(want)
	if err != nil {
		t.Fatal(err)
	}
	if s.themePath != want || !s.Preview().ThemeAvailable {
		t.Errorf("theme path = %q, available = %v, want %q", s.themePath, s.Preview().ThemeAvailable, want)
	}
}
