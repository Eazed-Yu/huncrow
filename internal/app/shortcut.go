package app

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Shortcut is a key with its modifiers. ui.Cmd is the platform's Mod key:
// Command on macOS, Control elsewhere.
type Shortcut struct {
	Mods ui.Modifiers
	Key  ui.Key
}

// The workbench's shortcuts. They live here until the keymap's action table
// takes them over (M2); views name them, never the keys.
var (
	keyToggleLeftPanel   = Shortcut{ui.Cmd, ui.KeyB}
	keyToggleBottomPanel = Shortcut{ui.Cmd, ui.KeyJ}
	keyToggleTerminal    = Shortcut{ui.Ctrl, ui.KeyBackquote}
	keyViewFiles         = Shortcut{ui.Cmd | ui.Shift, ui.KeyE}
	keyViewSearch        = Shortcut{ui.Cmd | ui.Shift, ui.KeyF}
	keyViewGit           = Shortcut{ui.Ctrl | ui.Shift, ui.KeyG}
	keyGoToFile          = Shortcut{ui.Cmd, ui.KeyP}
)

// IsZero reports whether s names no key.
func (s Shortcut) IsZero() bool { return s.Key == ui.KeyUnknown }

// keyNames are the keys' captions, for the keys the workbench uses.
var keyNames = map[ui.Key]string{
	ui.KeyB: "B", ui.KeyE: "E", ui.KeyF: "F", ui.KeyG: "G", ui.KeyJ: "J", ui.KeyP: "P",
	ui.KeyBackquote: "`", ui.KeyBackslash: "\\", ui.KeyComma: ",",
}

// String writes s as the platform writes shortcuts: "⌃⇧G" on macOS,
// "Ctrl+Shift+G" elsewhere.
func (s Shortcut) String() string {
	if s.IsZero() {
		return ""
	}
	key := keyNames[s.Key]
	if runtime.GOOS == "darwin" {
		var b strings.Builder
		for _, m := range []struct {
			mod  ui.Modifiers
			sign string
		}{{ui.Ctrl, "⌃"}, {ui.Alt, "⌥"}, {ui.Shift, "⇧"}, {ui.Super, "⌘"}} {
			if s.Mods&m.mod != 0 {
				b.WriteString(m.sign)
			}
		}
		return b.String() + key
	}
	var parts []string
	for _, m := range []struct {
		mod  ui.Modifiers
		name string
	}{{ui.Ctrl, "Ctrl"}, {ui.Alt, "Alt"}, {ui.Shift, "Shift"}, {ui.Super, "Win"}} {
		if s.Mods&m.mod != 0 {
			parts = append(parts, m.name)
		}
	}
	return strings.Join(append(parts, key), "+")
}
