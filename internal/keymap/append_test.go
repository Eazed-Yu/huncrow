package keymap

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Licoy/huncrow/internal/fsutil"
)

func TestAppendUserCreatesAndDeduplicates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "keybindings.json")
	tap := Binding{Action: "editor.addCursorAbove", Keys: "alt alt+up", When: editorFocus}
	bindings := []Binding{
		{Action: "file.save", Keys: "Mod+S"},
		{Action: "file.save", Keys: "⌘s"},
		{Action: "file.save", Keys: "cmd+s", When: "editorFocus"},
		{Action: "file.saveAll", Keys: "command+s"},
		{Action: "-folder.open"},
		{Action: "-folder.open", Keys: " "},
		tap,
		{Action: tap.Action, Keys: "⌥ ⌥↑", When: tap.When},
	}
	want := []Binding{bindings[0], bindings[2], bindings[3], bindings[4], tap}
	if count, err := AppendUser(path, "darwin", bindings); count != len(want) || err != nil {
		t.Fatalf("AppendUser() = %d, %v, want %d, nil", count, err, len(want))
	}
	if loaded, err := LoadUser(path); err != nil || !slices.Equal(loaded, want) {
		t.Fatalf("LoadUser() = %v, %v, want %v", loaded, err, want)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(before), "[\n\t{") || strings.Count(string(before), `"when"`) != 2 {
		t.Fatalf("expected tab indentation and two when fields, got %q", before)
	}
	if count, err := AppendUser(path, "darwin", bindings); count != 0 || err != nil {
		t.Fatalf("repeated AppendUser() = %d, %v, want 0, nil", count, err)
	}
	if after, err := os.ReadFile(path); string(after) != string(before) || err != nil {
		t.Fatalf("file after repeated append = %q, %v, want %q", after, err, before)
	}
}

func TestAppendUserPreservesJSONC(t *testing.T) {
	const entry = `{"key":"Ctrl+]","command":"file.save","extra":[1,2,],}`
	const newEntry = `{"key":"ctrl+k s","command":"file.saveAll"}`
	for _, test := range []struct {
		name, source, want string
	}{
		{
			"trailing comma and CRLF",
			"// start ]\r\n[\r\n  " + entry + ", // inline ]\r\n  /* comment ] */\r\n  ] // end ]",
			"// start ]\r\n[\r\n  " + entry + ", // inline ]\r\n  /* comment ] */\r\n  " + newEntry + ",\r\n  ] // end ]",
		},
		{
			"line comment without trailing comma",
			"[\n\t" + entry + " // inline ]\n]",
			"[\n\t" + entry + ", // inline ]\n\t" + newEntry + "\n]",
		},
		{
			"compact array",
			"[" + entry + " /* comment ] */] // end ]\n",
			"[" + entry + ", /* comment ] */" + newEntry + "] // end ]\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "keybindings.json")
			if err := os.WriteFile(path, []byte(test.source), 0o600); err != nil {
				t.Fatal(err)
			}
			binding := Binding{Action: "file.saveAll", Keys: "ctrl+k s"}
			if count, err := AppendUser(path, "linux", []Binding{binding}); count != 1 || err != nil {
				t.Fatalf("AppendUser() = %d, %v, want 1, nil", count, err)
			}
			if after, err := os.ReadFile(path); string(after) != test.want || err != nil {
				t.Fatalf("file after append = %q, %v, want %q", after, err, test.want)
			}
			if loaded, err := LoadUser(path); err != nil || len(loaded) != 2 || loaded[1] != binding {
				t.Fatalf("LoadUser() = %v, %v, want the original binding followed by %v", loaded, err, binding)
			}
		})
	}
}

func TestAppendUserRejectsInvalidData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keybindings.json")
	for _, source := range []string{`{"bindings":[]}`, `null`, `[] /*`, `[{"key":null}]`, `[{"key":"a"}`} {
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		if count, err := AppendUser(path, "linux", []Binding{{Action: "file.save", Keys: "ctrl+s"}}); count != 0 || err == nil {
			t.Errorf("AppendUser() for %q = %d, %v, want 0 and error", source, count, err)
		}
		if after, err := os.ReadFile(path); string(after) != source || err != nil {
			t.Errorf("file after attempted append = %q, %v, want %q", after, err, source)
		}
	}
	const source = "[]\n"
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	bindings := []Binding{{Action: "file.save", Keys: "ctrl+s"}, {Action: "file.saveAll", Keys: "mystery+s"}}
	if count, err := AppendUser(path, "linux", bindings); count != 0 || err == nil {
		t.Errorf("AppendUser() with invalid shortcut = %d, %v, want 0 and error", count, err)
	}
	if after, err := os.ReadFile(path); string(after) != source || err != nil {
		t.Errorf("file after attempted append = %q, %v, want %q", after, err, source)
	}
}

func TestAppendUserPreservesExternalChanges(t *testing.T) {
	for _, test := range []struct {
		name     string
		original []byte
	}{
		{"edited existing file", []byte("[] // original\n")},
		{"created missing file", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "keybindings.json")
			const external = "[] // edited outside the app\n"
			if err := os.WriteFile(path, []byte(external), 0o600); err != nil {
				t.Fatal(err)
			}
			updated := []byte(`[{"key":"ctrl+s","command":"file.save"}]`)
			if err := writeUserBindings(path, test.original, updated); !errors.Is(err, fsutil.ErrDestinationChanged) {
				t.Fatalf("writeUserBindings() = %v, want a conflict", err)
			}
			if after, err := os.ReadFile(path); string(after) != external || err != nil {
				t.Fatalf("file after conflicting append = %q, %v, want %q", after, err, external)
			}
		})
	}
}

func TestAppendUserConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keybindings.json")
	const count = 8
	var calls sync.WaitGroup
	for i := range count {
		calls.Go(func() {
			binding := Binding{Action: "file.save", Keys: fmt.Sprintf("ctrl+%d", i)}
			if added, err := AppendUser(path, "linux", []Binding{binding}); added != 1 || err != nil {
				t.Errorf("AppendUser(%v) = %d, %v, want 1, nil", binding, added, err)
			}
		})
	}
	calls.Wait()
	if loaded, err := LoadUser(path); err != nil || len(loaded) != count {
		t.Fatalf("LoadUser() = %v, %v, want %d bindings", loaded, err, count)
	}
}
