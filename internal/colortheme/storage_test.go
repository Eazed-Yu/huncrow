package colortheme

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestCreateCustomThemeRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "themes")
	theme, err := CreateCustomTheme(dir, "Editable Theme", "github")
	if err != nil {
		t.Fatal(err)
	}
	base, _ := NewRegistry(nil).Lookup("github")
	if theme.Name != "Editable Theme" || theme.ID != "user:editable-theme" || theme.Source != "custom" || theme.Kind != KindDual || !reflect.DeepEqual(theme.Light, base.Light) || !reflect.DeepEqual(theme.Dark, base.Dark) {
		t.Fatalf("custom theme = %+v", theme)
	}
	data, err := os.ReadFile(theme.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Format      string
		Kind        Kind
		Light, Dark struct {
			Base   string
			Syntax map[string]string
			ANSI   []string
		}
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if file.Format != "huncrow" || file.Kind != KindDual || !strings.Contains(string(data), "\n  \"light\"") {
		t.Fatalf("unreadable theme document: %s", data)
	}
	if file.Light.Base != base.Light.Base.Hex() || len(file.Light.Syntax) != 8 || len(file.Light.ANSI) != 16 || file.Dark.Base != base.Dark.Base.Hex() || len(file.Dark.Syntax) != 8 || len(file.Dark.ANSI) != 16 {
		t.Fatalf("incomplete theme document: %+v", file)
	}
	if items, warnings := LoadDir(dir); len(items) != 1 || !reflect.DeepEqual(items[0], theme) || len(warnings) != 0 {
		t.Fatalf("reloaded themes = %+v, warnings = %+v", items, warnings)
	}
	writeThemeFixture(t, theme.FilePath, strings.Replace(string(data), `"name": "Editable Theme"`, `"name": "New Name"`, 1))
	changed, err := LoadFile(theme.FilePath)
	if err != nil || changed.ID != theme.ID || changed.Name != "New Name" {
		t.Fatalf("edited theme = %+v, %v", changed, err)
	}
	copy, err := CreateCustomTheme(dir, "Derived", theme.ID)
	if err != nil || !reflect.DeepEqual(copy.Light, theme.Light) || !reflect.DeepEqual(copy.Dark, theme.Dark) {
		t.Fatalf("derived theme = %+v, %v", copy, err)
	}
}

func TestCreateCustomThemeChoosesSingleOrDefaultBase(t *testing.T) {
	dir := t.TempDir()
	light, err := CreateCustomTheme(dir, "Quiet", "quiet-light")
	if err != nil || light.Kind != KindLight || light.Light == nil || light.Light.Dark || light.Dark != nil {
		t.Fatalf("light custom theme = %+v, %v", light, err)
	}
	defaultTheme, err := CreateCustomTheme(dir, "Fallback", "missing")
	if err != nil || defaultTheme.Kind != KindDual || !reflect.DeepEqual(defaultTheme.Light, huncrowLight) || !reflect.DeepEqual(defaultTheme.Dark, huncrowDark) {
		t.Fatalf("default custom theme = %+v, %v", defaultTheme, err)
	}
	if _, err := CreateCustomTheme(dir, "  ", DefaultID); err == nil {
		t.Fatal("accepted an empty theme name")
	}
}

func TestImportThemeFiles(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "settings", "themes")
	base := filepath.Join(dir, "source", "shared.jsonc")
	source := filepath.Join(dir, "source", "theme.JSON")
	writeThemeFixture(t, base, `{"colors":{"editor.background":"#191920", "editor.foreground":"#c1c1d1"}}`)
	writeThemeFixture(t, source, `{"name":"../../NUL", "author":"Local Author", "include":"./shared.jsonc"}`)
	fromJSON, err := ImportFile(source, dest)
	if err != nil || len(fromJSON) != 1 {
		t.Fatalf("JSON import = %+v, %v", fromJSON, err)
	}
	theme := fromJSON[0]
	if theme.FilePath != filepath.Join(dest, "theme-nul.json") || theme.ID != "user:theme-nul" || theme.Name != "../../NUL" || theme.Author != "Local Author" || theme.Source != "vscode" || theme.Dark == nil || theme.Dark.Text.Hex() != "#c1c1d1" {
		t.Fatalf("imported JSON theme = %+v", theme)
	}
	if err := os.Remove(base); err != nil {
		t.Fatal(err)
	}
	archive := makeThemeVSIX(t, map[string]string{
		vsixManifest: `{"publisher":"test-publisher", "contributes": {"themes": [
			{"label":"NUL", "path":"A.json"}, {"label":"Light", "path":"B.json"}
		]}}`,
		"extension/A.json": `{"type":"dark", "colors":{"editor.background":"#123456"}}`,
		"extension/B.json": `{"type":"light", "colors":{"editor.background":"#f8f6f4"}}`,
	})
	archivePath := filepath.Join(dir, "pack.VSIX")
	if err := os.WriteFile(archivePath, gzipThemeVSIX(t, archive), 0o600); err != nil {
		t.Fatal(err)
	}
	fromVSIX, err := ImportFile(archivePath, dest)
	if err != nil || len(fromVSIX) != 2 {
		t.Fatalf("VSIX import = %+v, %v", fromVSIX, err)
	}
	if fromVSIX[0].FilePath != filepath.Join(dest, "theme-nul-2.json") || fromVSIX[0].ID != "user:theme-nul-2" || fromVSIX[1].Kind != KindLight {
		t.Fatalf("VSIX themes = %+v", fromVSIX)
	}
	themes, warnings := LoadDir(dest)
	if len(themes) != 3 || len(warnings) != 0 {
		t.Fatalf("reloaded themes = %+v, warnings = %+v", themes, warnings)
	}
	registry := NewRegistry(themes)
	for _, saved := range append(fromJSON, fromVSIX...) {
		reloaded, ok := registry.Lookup(saved.ID)
		if !ok || !reflect.DeepEqual(reloaded, saved) {
			t.Fatalf("reloaded %+v, want %+v", reloaded, saved)
		}
	}
	if _, err := ImportFile(filepath.Join(dir, "unsupported.txt"), dest); err == nil {
		t.Fatal("accepted an unsupported extension")
	}
}

func TestConcurrentCustomThemesKeepUniqueRoundTripIDs(t *testing.T) {
	dir := t.TempDir()
	const writers = 10
	saved := make([]Theme, writers)
	var group sync.WaitGroup
	for i := range saved {
		group.Go(func() {
			theme, err := CreateCustomTheme(dir, strings.Repeat("安", 80), "quiet-light")
			if err != nil {
				t.Error(err)
				return
			}
			saved[i] = theme
		})
	}
	group.Wait()
	loaded, warnings := LoadDir(dir)
	if len(loaded) != writers || len(warnings) != 0 {
		t.Fatalf("loaded %d themes, warnings = %+v", len(loaded), warnings)
	}
	registry := NewRegistry(loaded)
	seen := make(map[string]bool, writers)
	for _, expected := range saved {
		actual, ok := registry.Lookup(expected.ID)
		if !ok || seen[expected.ID] || !reflect.DeepEqual(actual, expected) {
			t.Fatalf("reloaded %+v, want unique %+v", actual, expected)
		}
		seen[expected.ID] = true
	}
}

func TestThemeStorageRollsBackPackOnFailure(t *testing.T) {
	dir := t.TempDir()
	// A corrupt pre-existing file still reserves its filesystem name.
	existing := filepath.Join(dir, "sample.json")
	writeThemeFixture(t, existing, "incomplete")
	theme := Theme{Name: "Sample", Source: "custom", Kind: KindLight, Light: huncrowLight}
	stored, err := storeThemes(dir, []Theme{theme, {Name: "broken", Kind: KindDual}})
	if err == nil || stored != nil {
		t.Fatalf("store = %+v, %v", stored, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "sample.json" {
		t.Fatalf("entries after rollback = %+v, %v", entries, err)
	}
	contents, err := os.ReadFile(existing)
	if err != nil || string(contents) != "incomplete" {
		t.Fatalf("pre-existing file = %q, %v", contents, err)
	}
}

func TestDeleteUserThemeBoundary(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "themes")
	outside := filepath.Join(parent, "themes-other", "original.json")
	inside := filepath.Join(dir, "nested", "original.json")
	writeThemeFixture(t, outside, `{"dark":{}}`)
	writeThemeFixture(t, inside, `{"light":{}}`)
	writeThemeFixture(t, filepath.Join(dir, "untouched.txt"), "unrelated")
	for _, file := range []string{dir, outside, filepath.Dir(inside), filepath.Join(dir, "untouched.txt")} {
		if err := DeleteUserTheme(dir, file); err == nil {
			t.Errorf("unexpectedly removed %s", file)
		}
	}
	if err := DeleteUserTheme(dir, inside); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(inside); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("deleted theme Stat error = %v", err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(dir, "link")); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.json")); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{filepath.Join(dir, "link", "original.json"), filepath.Join(dir, "link.json"), dir + string(os.PathSeparator) + "link/../original.json"} {
		if err := DeleteUserTheme(dir, file); err == nil {
			t.Errorf("unexpectedly removed escaped theme %s", file)
		}
	}
	if contents, err := os.ReadFile(outside); err != nil || string(contents) != `{"dark":{}}` {
		t.Fatalf("outside theme = %q, %v", contents, err)
	}
}

func TestDeleteCreatedThemeWithRelativeThemesDirectory(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.Rel(wd, t.TempDir())
	if err != nil {
		t.Skipf("temp directory does not share working directory volume: %v", err)
	}
	theme, err := CreateCustomTheme(dir, "Temporary", DefaultID)
	if err != nil {
		t.Fatal(err)
	}
	loaded, warnings := LoadDir(dir)
	if len(loaded) != 1 || len(warnings) != 0 || loaded[0].FilePath != theme.FilePath {
		t.Fatalf("loaded = %+v, warnings = %+v, created = %+v", loaded, warnings, theme)
	}
	if err := DeleteUserTheme(dir, loaded[0].FilePath); err != nil {
		t.Fatal(err)
	}
	if themes, warnings := LoadDir(dir); len(themes) != 0 || len(warnings) != 0 {
		t.Fatalf("after delete = %+v, %+v", themes, warnings)
	}
}
