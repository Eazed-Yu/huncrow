package keymap

// Binding maps a shortcut to an action, optionally limited by a context expression.
type Binding struct {
	Action string
	Keys   string
	When   string
}

var actionDefaults = [...]struct {
	name      string
	macKeys   string
	otherKeys string
	when      string
	passToApp bool
}{
	{"omnibar.files", "mod+p", "ctrl+p", "", true},
	{"omnibar.commands", "mod+shift+p", "ctrl+shift+p", "", true},
	{"omnibar.symbols", "mod+shift+o", "ctrl+shift+o", "", false},
	{"omnibar.line", "ctrl+g", "ctrl+g", "", false},
	{"file.save", "mod+s", "ctrl+s", "", false},
	{"file.saveAs", "shift+mod+s", "ctrl+shift+s", "", false},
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
	{"editor.moveToOtherGroup", "", "", "", false},
	{"editor.focusOtherGroup", "", "", "", false},
	{"nav.back", "ctrl+-", "alt+left", "", false},
	{"nav.forward", "ctrl+shift+-", "alt+right", "", false},
	{"editor.suggest", "ctrl+space", "ctrl+space", "", false},
	{"editor.definition", "f12", "f12", "", false},
	{"git.commit", "mod+enter", "ctrl+enter", "gitCommitFocus", false},
	{"settings.open", "mod+,", "ctrl+,", "", true},
	{"tree.rename", "enter", "f2", "treeFocus", false},
	{"tree.open", "mod+down", "enter", "treeFocus", false},
	{"tree.delete", "mod+backspace", "delete", "treeFocus", false},
	{"tree.newFile", "", "", "treeFocus", false},
	{"tree.newFolder", "", "", "treeFocus", false},
	{"tree.collapseAll", "", "", "treeFocus", false},
}

// Defaults returns the default bindings for goos in action table order,
// including actions without a default shortcut.
func Defaults(goos string) []Binding {
	bindings := make([]Binding, 0, len(actionDefaults))
	for _, action := range actionDefaults {
		keys := action.otherKeys
		if goos == "darwin" {
			keys = action.macKeys
		}
		bindings = append(bindings, Binding{Action: action.name, Keys: keys, When: action.when})
	}
	return bindings
}

// Actions returns the registered actions in default table order.
func Actions() []string {
	actions := make([]string, 0, len(actionDefaults))
	for _, action := range actionDefaults {
		actions = append(actions, action.name)
	}
	return actions
}

func actionProperties(name string) (known, passToApp bool) {
	for _, action := range actionDefaults {
		if action.name == name {
			return true, action.passToApp
		}
	}
	return false, false
}
