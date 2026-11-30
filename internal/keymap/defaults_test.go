package keymap

import (
	"slices"
	"testing"
)

func TestDefaults(t *testing.T) {
	want := []struct {
		action, mac, other, when string
		passes                   bool
	}{
		{"omnibar.files", "mod+p", "ctrl+p", "", true},
		{"omnibar.commands", "mod+shift+p", "ctrl+shift+p", "", true},
		{"omnibar.symbols", "mod+shift+o", "ctrl+shift+o", "", false},
		{"omnibar.line", "ctrl+g", "ctrl+g", "", false},
		{"file.save", "mod+s", "ctrl+s", "", false},
		{"file.saveAll", "alt+mod+s", "ctrl+k s", "", false},
		{"tab.close", "mod+w", "ctrl+w", "", false},
		{"file.new", "mod+n", "ctrl+n", "", false},
		{"folder.open", "mod+o", "ctrl+k ctrl+o", "", false},
		{"view.files", "mod+shift+e", "ctrl+shift+e", "", true},
		{"view.search", "mod+shift+f", "ctrl+shift+f", "", true},
		{"view.git", "ctrl+shift+g", "ctrl+shift+g", "", true},
		{"panel.left", "mod+b", "ctrl+b", "", true},
		{"panel.bottom", "mod+j", "ctrl+j", "", true},
		{"terminal.toggle", "ctrl+`", "ctrl+`", "", true},
		{"terminal.new", "ctrl+shift+`", "ctrl+shift+`", "", true},
		{"editor.find", "mod+f", "ctrl+f", "", false},
		{"editor.replace", "alt+mod+f", "ctrl+h", "", false},
		{"editor.split", `mod+\`, `ctrl+\`, "", false},
		{"nav.back", "ctrl+-", "alt+left", "", false},
		{"nav.forward", "ctrl+shift+-", "alt+right", "", false},
		{"editor.suggest", "ctrl+space", "ctrl+space", "", false},
		{"editor.definition", "f12", "f12", "", false},
		{"git.commit", "mod+enter", "ctrl+enter", "gitCommitFocus", false},
		{"settings.open", "mod+,", "ctrl+,", "", true},
	}
	if actions := Actions(); len(actions) != len(want) {
		t.Fatalf("Actions length = %d, want %d", len(actions), len(want))
	} else {
		for i, expected := range want {
			if actions[i] != expected.action {
				t.Errorf("Actions[%d] = %q, want %q", i, actions[i], expected.action)
			}
		}
	}
	for _, goos := range []string{"darwin", "windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			bindings := Defaults(goos)
			if len(bindings) != len(want) {
				t.Fatalf("Defaults length = %d, want %d", len(bindings), len(want))
			}
			keymap := New(goos, bindings, nil)
			if len(keymap.Warnings()) != 0 || len(keymap.Conflicts()) != 0 {
				t.Errorf("invalid defaults: warnings=%v, conflicts=%v", keymap.Warnings(), keymap.Conflicts())
			}
			for i, tt := range want {
				keys := tt.other
				if goos == "darwin" {
					keys = tt.mac
				}
				if expected := (Binding{tt.action, keys, tt.when}); bindings[i] != expected {
					t.Errorf("Defaults[%d] = %v, want %v", i, bindings[i], expected)
				}
				chord := mustParse(t, keys, goos)
				if got := keymap.PassToApp(chord); got != tt.passes {
					t.Errorf("PassToApp(%q) = %v, want %v", keys, got, tt.passes)
				}
				if got, pending := keymap.Resolve(chord, Context{"gitCommitFocus": true}); got != tt.action || pending {
					t.Errorf("Resolve(%q) = (%q, %v), want (%q, false)", keys, got, pending, tt.action)
				}
			}
			checkStandardKeys(t, goos, bindings)
		})
	}
}

func checkStandardKeys(t *testing.T, goos string, bindings []Binding) {
	t.Helper()
	for _, reserved := range []string{"mod+a", "mod+c", "mod+v", "mod+x", "mod+z", "mod+shift+z"} {
		chord := mustParse(t, reserved, goos)
		for _, binding := range bindings {
			keys := mustParse(t, binding.Keys, goos)
			if slices.Equal(keys[:1], chord) {
				t.Errorf("standard key %q begins default binding %+v", reserved, binding)
			}
		}
	}
}
