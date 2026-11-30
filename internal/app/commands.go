package app

import "github.com/egoist/mygo/ui/editor"

// commands is the workbench's command table: what each action of the
// keymap does. Actions of views still to come do nothing yet.
func (w *Workbench) commands() map[string]func() {
	return map[string]func(){
		// The omnibar lands with F2-1.
		"omnibar.files":    func() {},
		"omnibar.commands": func() {},
		"omnibar.symbols":  func() {},
		"omnibar.line":     func() { w.runEditor(editor.GoToLine) },
		"file.save":        w.saveActive,
		"file.saveAll":     w.saveAll,
		"tab.close":        w.closeActive,
		"file.new":         func() { w.startCreate(false) },
		"folder.open":      w.chooseFolder,
		"view.files":       func() { w.showView(viewFiles) },
		"view.search":      func() { w.showView(viewSearch) },
		"view.git":         func() { w.showView(viewGit) },
		"panel.left":       func() { w.leftOpen = !w.leftOpen },
		"panel.bottom":     func() { w.bottomOpen = !w.bottomOpen },
		"terminal.toggle":  w.toggleTerminal,
		"terminal.new":     func() { w.bottomOpen, w.section = true, sectionTerminal },
		"editor.find":      func() { w.runEditor(editor.Find) },
		"editor.replace":   func() { w.runEditor(editor.FindReplace) },
		// Splitting the editor lands with M2.
		"editor.split":      func() {},
		"nav.back":          w.goBack,
		"nav.forward":       w.goForward,
		"editor.suggest":    func() { w.runEditor(editor.ShowCompletions) },
		"editor.definition": func() { w.runEditor(editor.GoToDefinition) },
		// The commit box lands with M3.
		"git.commit":    func() {},
		"settings.open": w.openSettings,
	}
}

// run runs action, as its keys or a control ask.
func (w *Workbench) run(action string) {
	if fn := w.cmds[action]; fn != nil {
		fn()
	}
}

// runEditor runs cmd in the editor of the active tab, if it shows one.
func (w *Workbench) runEditor(cmd editor.Command) {
	if t := w.activeTab(); t != nil && t.st != nil {
		t.st.Run(cmd)
	}
}
