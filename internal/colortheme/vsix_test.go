package colortheme

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
)

func makeThemeVSIX(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, files[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func gzipThemeVSIX(t *testing.T, data []byte) []byte {
	t.Helper()
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return compressed.Bytes()
}

func TestParseVSIXThemes(t *testing.T) {
	data := makeThemeVSIX(t, map[string]string{
		"extension/": "",
		"extension/package.json": `{"publisher":"example", "contributes": {"themes": [
			{"label":"Ocean", "uiTheme":"hc-light", "path":"./themes/light.json"},
			{"label":"Ocean", "uiTheme":"vs", "path":"./themes/dark.json"},
			{"label":"%label.localized%", "path":"./themes/localized.json"},
			{"label":"%label.unknown%", "path":"./themes/unknown.json"},
		]}}`,
		"extension/package.nls.json":      `{"label.localized":"Local Name"}`,
		"extension/themes/light.json":     `{"name":"Internal", "include":"../shared/workbench.json", "tokenColors":"../shared/syntax.tmTheme", "colors":{"editor.background":"#f6f7f8"}}`,
		"extension/themes/dark.json":      `{"author":"File Author", "type":"dark", "colors":{"editor.background":"#202329"}}`,
		"extension/themes/localized.json": `{"type":"light"}`,
		"extension/themes/unknown.json":   `{"name":"File Name", "type":"dark"}`,
		"extension/shared/workbench.json": `{"colors":{"titleBar.activeBackground":"#d8d9da"}}`,
		"extension/shared/syntax.tmTheme": exampleTextMateTheme,
		"extension/themes/ignored.json":   `invalid JSON ignored because it is not contributed`,
	})
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"raw zip", data},
		{"gzip-wrapped zip", gzipThemeVSIX(t, data)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			themes, err := ParseVSIX(tc.data)
			if err != nil {
				t.Fatal(err)
			}
			if len(themes) != 4 {
				t.Fatalf("themes = %+v", themes)
			}
			light, dark := themes[0], themes[1]
			if light.Kind != KindLight || light.Name != "Ocean" || light.ID != "user:ocean" || light.Author != "example" || light.Source != "vscode" || light.FilePath != "" {
				t.Fatalf("light = %+v", light)
			}
			if light.Light == nil || light.Light.Base.Hex() != "#f6f7f8" || light.Light.Chrome.Hex() != "#d8d9da" || light.Light.Syntax.Function.Hex() != "#334455" {
				t.Fatalf("light palette = %+v", light.Light)
			}
			if dark.Kind != KindDark || dark.Name != "Ocean" || dark.ID != "user:ocean-2" || dark.Author != "File Author" || dark.Dark == nil || dark.Dark.Base.Hex() != "#202329" {
				t.Fatalf("dark = %+v", dark)
			}
			if themes[2].Name != "Local Name" || themes[3].Name != "File Name" {
				t.Fatalf("localized and fallback labels = %q and %q", themes[2].Name, themes[3].Name)
			}
		})
	}
}

func TestParseVSIXRejectsInvalidArchives(t *testing.T) {
	if _, err := ParseVSIX([]byte("not a zip")); err == nil {
		t.Fatal("accepted invalid archive bytes")
	}
	for _, tc := range []struct {
		name, manifest, reference, archiveMember, errorText string
	}{
		{name: "missing manifest", errorText: "extension/package.json"},
		{name: "no declarations", manifest: `{"contributes":{}}`, errorText: "declares no color themes"},
		{name: "absolute contribution", reference: "/outside.json", errorText: "invalid VSIX theme reference"},
		{name: "Windows contribution", reference: `C:\outside.json`, errorText: "invalid VSIX theme reference"},
		{name: "outside extension", reference: "../outside.json", errorText: "escapes the extension directory"},
		{name: "missing theme", reference: "themes/missing.json", errorText: "themes/missing.json"},
		{name: "include cycle", reference: "themes/cycle.json", errorText: "include cycle"},
		{name: "escaped include", reference: "themes/out.json", errorText: "escapes the extension directory"},
		{name: "escaped ZIP member", reference: "themes/cycle.json", archiveMember: "extension/../../escaped", errorText: "VSIX"},
		{name: "aliased ZIP member", reference: "themes/cycle.json", archiveMember: "extension/themes/./cycle.json", errorText: "VSIX"},
		{name: "duplicate ZIP member", reference: "themes/cycle.json", archiveMember: "extension/themes/cycle.json/", errorText: "duplicate VSIX archive path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				"extension/themes/cycle.json": `{"include":"./cycle.json"}`,
				"extension/themes/out.json":   `{"include":"../../extension/themes/cycle.json"}`,
				"outside.json":                `{"type":"dark"}`,
			}
			if tc.archiveMember != "" {
				files[tc.archiveMember] = ""
			}
			if tc.manifest != "" {
				files[vsixManifest] = tc.manifest
			} else if tc.reference != "" {
				files[vsixManifest] = fmt.Sprintf(`{"contributes":{"themes":[{"path":%q}]}}`, tc.reference)
			}
			themes, err := ParseVSIX(makeThemeVSIX(t, files))
			if err == nil || !strings.Contains(err.Error(), tc.errorText) || themes != nil {
				t.Fatalf("ParseVSIX = %+v, %v, want %q", themes, err, tc.errorText)
			}
		})
	}
}
