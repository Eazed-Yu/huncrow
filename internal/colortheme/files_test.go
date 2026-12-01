package colortheme

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeThemeFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestParseCustomThemeSchemes(t *testing.T) {
	data := []byte(`{
		/* Human editable colors */
		"name": "Custom",
		"light": {"base": "#abcd", "syntax": {"keyword": "#abc",}, "ansi": ["#012", "#345",]},
		"dark": {"text2": "#fff", "syntax.comment": "#167456", "ansi.15": "#ee6911"},
	}`)
	theme, err := ParseThemeFile(data, "ignored")
	if err != nil {
		t.Fatal(err)
	}
	if theme.ID != "user:custom" || theme.Name != "Custom" || theme.Source != "custom" || theme.Kind != KindDual {
		t.Fatalf("theme = %+v", theme)
	}
	light, dark := *huncrowLight, *huncrowDark
	light.Base = Color{170, 187, 204, 221}
	light.Syntax.Keyword = Color{170, 187, 204, 255}
	light.ANSI[0], light.ANSI[1] = Color{0, 17, 34, 255}, Color{51, 68, 85, 255}
	dark.Text2 = Color{255, 255, 255, 255}
	dark.Syntax.Comment = Color{22, 116, 86, 255}
	dark.ANSI[15] = Color{238, 105, 17, 255}
	if theme.Light == nil || *theme.Light != light || theme.Dark == nil || *theme.Dark != dark {
		t.Fatalf("schemes = %+v / %+v, want %+v / %+v", theme.Light, theme.Dark, light, dark)
	}
}

func TestParseCustomThemePalette(t *testing.T) {
	for _, tc := range []struct {
		name, json string
		kind       Kind
		base       string
	}{
		{"light", `{"format":"huncrow", "light": {}}`, KindLight, huncrowLight.Base.Hex()},
		{"dark", `{"dark": {}}`, KindDark, huncrowDark.Base.Hex()},
		{"inferred light", `{"palette": {"base": "#fafafa"}}`, KindLight, "#fafafa"},
		{"inferred dark", `{"palette": {}}`, KindDark, huncrowDark.Base.Hex()},
		{"explicit light", `{"kind":"light", "palette":{"base":"#232323"}}`, KindLight, "#232323"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			theme, err := ParseThemeFile([]byte(tc.json), "File name")
			if err != nil {
				t.Fatal(err)
			}
			if theme.Name != "File name" || theme.ID != "user:file-name" || theme.Kind != tc.kind {
				t.Fatalf("theme = %+v", theme)
			}
			if tc.kind == KindLight {
				if theme.Light == nil || theme.Light.Dark || theme.Light.Base.Hex() != tc.base || theme.Dark != nil {
					t.Fatalf("unexpected light theme: %+v, scheme %+v", theme, theme.Light)
				}
			} else if theme.Dark == nil || !theme.Dark.Dark || theme.Dark.Base.Hex() != tc.base || theme.Light != nil {
				t.Fatalf("unexpected dark theme: %+v, scheme %+v", theme, theme.Dark)
			}
		})
	}
}

func TestParseCustomThemeRejectsInvalidFields(t *testing.T) {
	for _, data := range []string{
		`{"format": "huncrow"}`,
		`{"kind": "dark", "light": {}}`,
		`{"kind": "something", "palette": {}}`,
		`{"light": {}, "palette": {}}`,
		`{"dark": null}`,
		`{"dark": {"text": "red"}}`,
		`{"dark": {"base": false}}`,
		`{"light": {"syntax": null}}`,
		`{"light": {"syntax": {"keyword": null}}}`,
		`{"dark": {"ansi": {"0": "#333"}}}`,
		`{"dark": {"ansi": ["#333", null]}}`,
		`{"dark": {"ansi.0": "#fff", "ansi": ["#333"]}}`,
	} {
		if _, err := ParseThemeFile([]byte(data), "invalid"); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
}

func TestLoadThemeDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "themes")
	if themes, warnings := LoadDir(dir); themes != nil || warnings != nil {
		t.Fatalf("missing dir = %+v, %+v", themes, warnings)
	}
	corrupt := filepath.Join(dir, "broken.json")
	valid := filepath.Join(dir, "valid.JSON")
	writeThemeFixture(t, corrupt, `{"colors":`)
	writeThemeFixture(t, valid, `{"colors": {"editor.background": "#f1f1f1"}}`)
	writeThemeFixture(t, filepath.Join(dir, "nested", "valid.json"), `{"light": {}}`)
	writeThemeFixture(t, filepath.Join(dir, "ignored.vsix"), `not a theme`)
	if err := os.Mkdir(filepath.Join(dir, "ignored.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	themes, warnings := LoadDir(dir)
	if len(themes) != 1 || themes[0].FilePath != valid || themes[0].Name != "valid" || themes[0].Source != "vscode" {
		t.Fatalf("themes = %+v", themes)
	}
	if len(warnings) != 1 || warnings[0].File != corrupt || warnings[0].Msg == "" {
		t.Fatalf("warnings = %+v", warnings)
	}
}

func TestLoadThemeRelativeReferences(t *testing.T) {
	dir := t.TempDir()
	primary := filepath.Join(dir, "themes", "main.json")
	base := filepath.Join(dir, "shared", "base.jsonc")
	writeThemeFixture(t, base, `{"type": "light", "colors": {"editor.background":"#eee", "editor.foreground":"#121212"},}`)
	writeThemeFixture(t, primary, `{"include":"../shared/base.jsonc", "colors":{"editor.background":"#abcdef"}}`)
	theme, err := LoadFile(primary)
	if err != nil {
		t.Fatal(err)
	}
	if theme.FilePath != primary || theme.ID != "user:main" || theme.Light == nil || theme.Light.Base.Hex() != "#abcdef" || theme.Light.Text.Hex() != "#121212" {
		t.Fatalf("theme = %+v, light = %+v", theme, theme.Light)
	}
	writeThemeFixture(t, base, `{"include":"../themes/./main.json"}`)
	if _, err := LoadFile(primary); err == nil || !strings.Contains(err.Error(), "include cycle") {
		t.Fatalf("cycle error = %v", err)
	}
	writeThemeFixture(t, primary, `{"include":"https://example.test/base.json"}`)
	if _, err := LoadFile(primary); err == nil || !strings.Contains(err.Error(), "relative file path") {
		t.Fatalf("URL reference error = %v", err)
	}
}

func TestLoadThemeSymlinkIncludeCycle(t *testing.T) {
	dir := t.TempDir()
	primary := filepath.Join(dir, "main.json")
	writeThemeFixture(t, primary, `{"include":"./alias.jsonc"}`)
	if err := os.Symlink("main.json", filepath.Join(dir, "alias.jsonc")); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	if _, err := LoadFile(primary); err == nil || !strings.Contains(err.Error(), "include cycle") {
		t.Fatalf("symlink cycle error = %v", err)
	}
}
