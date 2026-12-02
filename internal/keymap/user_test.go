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

func TestLoadUserTreeBinding(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keybindings.json")
	data := `[{"key":"mod+shift+n","command":"tree.newFile","when":"treeFocus"}]`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	bindings, err := LoadUser(path)
	if err != nil {
		t.Fatal(err)
	}
	keymap := New("darwin", Defaults("darwin"), bindings)
	if warnings := keymap.Warnings(); len(warnings) != 0 {
		t.Errorf("Warnings = %v, want none", warnings)
	}
	wantConflicts := [][]Binding{{
		{Action: "window.new", Keys: "mod+shift+n"},
		{Action: "tree.newFile", Keys: "mod+shift+n", When: "treeFocus"},
	}, {
		{Action: "editor.find", Keys: "mod+f"},
		{Action: "git.log.focusFilter", Keys: "mod+f", When: "gitLogFocus"},
	}}
	if conflicts := keymap.Conflicts(); !slices.EqualFunc(conflicts, wantConflicts, slices.Equal) {
		t.Errorf("Conflicts = %v, want %v", conflicts, wantConflicts)
	}
	chord := mustParse(t, "mod+shift+n", "darwin")
	if got := keymap.KeysFor("tree.newFile"); len(got) != 1 || !slices.Equal(got[0], chord) {
		t.Errorf("KeysFor(tree.newFile) = %v, want [%v]", got, chord)
	}
	if got, pending := keymap.Resolve(chord, Context{"treeFocus": true}); got != "tree.newFile" || pending {
		t.Errorf("Resolve with tree focus = (%q, %v), want (tree.newFile, false)", got, pending)
	}
	if got, pending := keymap.Resolve(chord, Context{"treeFocus": false}); got != "window.new" || pending {
		t.Errorf("Resolve outside the tree = (%q, %v), want (window.new, false)", got, pending)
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
