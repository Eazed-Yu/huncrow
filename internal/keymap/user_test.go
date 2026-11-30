package keymap

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLoadUserJSONC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keybindings.jsonc")
	data := `// Key bindings in priority order.
[
  /* inline comments and trailing commas */
  { "key": "Ctrl+\\", "command": "editor.split", "when": "editor", /* preserve line */ },
  { "key": "ctrl+k s", "command": "file.saveAll", "extra": [1, 2,], },
  { "command": "-folder.open" },
  { "key": "ctrl+/", "command": "editor.find", "when": "/* \"quoted\" \\ // */, ]", },
] // no final newline`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	bindings, err := LoadUser(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []Binding{
		{"editor.split", `Ctrl+\`, "editor"},
		{"file.saveAll", "ctrl+k s", ""},
		{"-folder.open", "", ""},
		{"editor.find", "ctrl+/", `/* "quoted" \ // */, ]`},
	}
	if !slices.Equal(bindings, want) {
		t.Errorf("LoadUser = %#v, want %#v", bindings, want)
	}
	keymap := New("linux", Defaults("linux"), bindings)
	if warnings := keymap.Warnings(); len(warnings) != 1 || warnings[0].Index != 3 {
		t.Errorf("Warnings = %v, want one warning for invalid When in fourth binding", warnings)
	}
	if got := keymap.KeysFor("folder.open"); len(got) != 0 {
		t.Errorf("loaded removal left folder.open bindings %v", got)
	}
}

func TestLoadUserMissingAndIOError(t *testing.T) {
	dir := t.TempDir()
	if bindings, err := LoadUser(filepath.Join(dir, "missing.jsonc")); bindings != nil || err != nil {
		t.Errorf("LoadUser(missing) = (%v, %v), want (nil, nil)", bindings, err)
	}
	var pathErr *os.PathError
	if bindings, err := LoadUser(dir); bindings != nil || !errors.As(err, &pathErr) {
		t.Errorf("LoadUser(directory) = (%v, %v), want (nil, *os.PathError)", bindings, err)
	}
}

func TestLoadUserRejectsInvalidJSONC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keybindings.jsonc")
	for _, data := range []string{
		"", "null", "{}", "[null]", `["ctrl+s"]`, "[1]", `[{"key":1}]`, `[{"key":null}]`,
		`[{"command":true}]`, `[{"when":[]}]`, `[{"key":"a"}] {}`, "[] /*", "/*/", `[{"key":"a}]`,
		"[, ]", "[{,}]", `[{},,]`, `[{"key":"a",,}]`, `[{"key":,}]`, "[1, /* comment */, ]", `[{}, /* */ ,]`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := LoadUser(path); err == nil || got != nil {
			t.Errorf("LoadUser(%q) = (%#v, %v), want nil bindings and error", data, got, err)
		}
	}
}

func TestLoadUserEmptyArray(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keybindings.jsonc")
	if err := os.WriteFile(path, []byte("[ /* no bindings */ ]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadUser(path); err != nil || got == nil || len(got) != 0 {
		t.Errorf("LoadUser(empty array) = (%#v, %v), want empty non-nil slice", got, err)
	}
}
