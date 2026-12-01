package colortheme

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestNextCustomThemeName(t *testing.T) {
	tests := []struct {
		label    string
		baseName string
		files    []string
		want     string
	}{
		{label: "blank", baseName: " \t\n", want: "Custom Theme"},
		{label: "blank collision", files: []string{"custom-theme.json", "custom-theme-2.json"}, want: "Custom Theme 3"},
		{label: "base", baseName: " Dracula ", want: "Dracula Custom"},
		{label: "already custom", baseName: "Dracula Custom", want: "Dracula Custom"},
		{label: "existing custom collision", baseName: "Dracula Custom", files: []string{"dracula-custom.json"}, want: "Dracula Custom 2"},
		{label: "normalized filename collision", baseName: "Dracula +", files: []string{"dracula-custom.json"}, want: "Dracula + Custom 2"},
		{label: "unrelated extension", baseName: "Dracula", files: []string{"dracula-custom.txt"}, want: "Dracula Custom"},
	}
	for _, test := range tests {
		t.Run(test.label, func(t *testing.T) {
			dir := t.TempDir()
			for _, file := range test.files {
				writeThemeFixture(t, filepath.Join(dir, file), "invalid theme")
			}
			if got := NextCustomThemeName(dir, test.baseName); got != test.want {
				t.Errorf("NextCustomThemeName(%q) = %q, want %q", test.baseName, got, test.want)
			}
		})
	}
}

func TestNextCustomThemeNameWithoutDirectory(t *testing.T) {
	for _, dir := range []string{"", filepath.Join(t.TempDir(), "missing")} {
		if got := NextCustomThemeName(dir, "Dracula"); got != "Dracula Custom" {
			t.Errorf("NextCustomThemeName(%q, Dracula) = %q, want Dracula Custom", dir, got)
		}
	}
}

func TestNextCustomThemeNameCreatesDistinctFiles(t *testing.T) {
	shortened := strings.Repeat("安", 30)
	longName := shortened + " " + strings.Repeat("安", 10)
	for _, test := range []struct {
		label    string
		baseName string
		want     []string
	}{
		{label: "ordinary", baseName: "Dracula", want: []string{"Dracula Custom", "Dracula Custom 2", "Dracula Custom 3"}},
		{label: "long Unicode", baseName: longName, want: []string{longName + " Custom", shortened + " Custom 2", shortened + " Custom 3"}},
	} {
		t.Run(test.label, func(t *testing.T) {
			dir := t.TempDir()
			paths := make(map[string]bool, len(test.want))
			for _, want := range test.want {
				name := NextCustomThemeName(dir, test.baseName)
				if name != want {
					t.Fatalf("NextCustomThemeName = %q, want %q", name, want)
				}
				theme, err := CreateCustomTheme(dir, name, DefaultID)
				if err != nil {
					t.Fatal(err)
				}
				if theme.Name != name || filepath.Base(theme.FilePath) != safeThemeSlug(name)+".json" || paths[theme.FilePath] {
					t.Fatalf("created %q at unexpected path %q", theme.Name, theme.FilePath)
				}
				paths[theme.FilePath] = true
			}
			if themes, warnings := LoadDir(dir); len(themes) != len(paths) || len(warnings) != 0 {
				t.Fatalf("loaded %d themes, warnings = %+v", len(themes), warnings)
			}
		})
	}
}
