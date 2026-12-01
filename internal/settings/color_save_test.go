package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveColorThemeSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.jsonc")
	settings := Defaults()
	settings.ColorTheme = "user:my-theme"
	settings.ColorCustomizations["editor.background"] = "#123456"
	saveAndCheck(t, path, settings, `{
  "workbench.colorCustomizations": {
    "editor.background": "#123456"
  },
  "workbench.colorTheme": "user:my-theme"
}
`)
	assertLoadedSettings(t, path, settings, nil)
	settings.ColorTheme = Defaults().ColorTheme
	settings.ColorCustomizations = nil
	saveAndCheck(t, path, settings, "{\n}\n")
	if settings.ColorCustomizations != nil {
		t.Fatal("Save mutated the input color customizations")
	}
	assertLoadedSettings(t, path, Defaults(), nil)
}

func TestSaveColorThemeSettingsPreserveJSONC(t *testing.T) {
	const source = `// Workbench colors
{
	"workbench.theme": "dark",
	"workbench.colorTheme" /* selection */
		: "user:old-theme", // keep selection note
	"workbench.colorCustomizations": {
		"panel.border": "\u0023ffffff", // keep spelling and order
		"editor.background" : "#123456", // keep background note
		// keep obsolete color note
		"obsolete.color": "old",
	},
	"editor.tabSize": 8,
	"editor.lineNumbers": true, // keep explicit default
	"lsp.servers": {
		/* keep explicit empty map */
	},
	"future.option": { "nested": [1, 2,], },
}
`
	crlf := func(text string) string { return strings.ReplaceAll(text, "\n", "\r\n") }
	path := writeSettings(t, crlf(source))
	settings, warnings, err := Load(path)
	if err != nil || len(warnings) != 1 || warnings[0].Key != "future.option" {
		t.Fatalf("Load error = %v, warnings = %v", err, warnings)
	}
	saveAndCheck(t, path, settings, crlf(source))
	settings.ColorTheme = "user:my-theme"
	settings.ColorCustomizations["editor.background"] = "#654321"
	delete(settings.ColorCustomizations, "obsolete.color")
	settings.ColorCustomizations["activityBar.background"] = "#abcdef"
	saveAndCheck(t, path, settings, crlf(`// Workbench colors
{
	"workbench.theme": "dark",
	"workbench.colorTheme" /* selection */
		: "user:my-theme", // keep selection note
	"workbench.colorCustomizations": {
		"panel.border": "\u0023ffffff", // keep spelling and order
		"editor.background" : "#654321", // keep background note
		// keep obsolete color note
		"activityBar.background": "#abcdef",
	},
	"editor.tabSize": 8,
	"editor.lineNumbers": true, // keep explicit default
	"lsp.servers": {
		/* keep explicit empty map */
	},
	"future.option": { "nested": [1, 2,], },
}
`))
	assertLoadedSettings(t, path, settings, []string{"future.option"})
	settings.ColorTheme = Defaults().ColorTheme
	settings.ColorCustomizations = map[string]string{}
	if err := Save(path, settings); err != nil {
		t.Fatal(err)
	}
	assertLoadedSettings(t, path, settings, []string{"future.option"})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, retained := range []string{
		"// Workbench colors\r\n{\r\n\t\"workbench.theme\": \"dark\",",
		"/* selection */", "// keep selection note", "// keep spelling and order",
		"// keep background note", "// keep obsolete color note",
		crlf(`	"editor.tabSize": 8,
	"editor.lineNumbers": true, // keep explicit default
	"lsp.servers": {
		/* keep explicit empty map */
	},
	"future.option": { "nested": [1, 2,], },
}
`),
	} {
		if !strings.Contains(string(data), retained) {
			t.Errorf("Save dropped %q from:\n%s", retained, data)
		}
	}
	if strings.Contains(string(data), `"workbench.colorTheme"`) || strings.Contains(string(data), `"workbench.colorCustomizations"`) {
		t.Fatalf("Save persisted default color settings:\n%s", data)
	}
}

func TestSaveCompactColorCustomizations(t *testing.T) {
	path := writeSettings(t, `{"workbench.colorCustomizations": {"color" : "red" /* color note */}}`)
	settings := Defaults()
	settings.ColorCustomizations["color"] = "blue"
	settings.ColorCustomizations["custom\x01color"] = "green"
	saveAndCheck(t, path, settings, `{"workbench.colorCustomizations": {"color" : "blue", /* color note */ "custom\u0001color": "green"}}`)
	assertLoadedSettings(t, path, settings, nil)
	delete(settings.ColorCustomizations, "color")
	saveAndCheck(t, path, settings, `{"workbench.colorCustomizations": { /* color note */ "custom\u0001color": "green"}}`)
	assertLoadedSettings(t, path, settings, nil)
}
