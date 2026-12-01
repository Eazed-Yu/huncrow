package app

import "github.com/Licoy/huncrow/locales"

// actionNames are the names of the keymap's actions, as the omnibar's
// commands and the shortcuts' settings show them.
var actionNames = map[string]func() string{
	actionCheckUpdates:        locales.MenuActionCheckUpdates,
	"omnibar.files":           locales.ActionOmnibarFiles,
	"omnibar.commands":        locales.ActionOmnibarCommands,
	"omnibar.symbols":         locales.ActionOmnibarSymbols,
	"omnibar.line":            locales.ActionOmnibarLine,
	"file.save":               locales.ActionFileSave,
	actionSaveAs:              locales.ActionFileSaveAs,
	"file.saveAll":            locales.ActionFileSaveAll,
	"tab.close":               locales.ActionTabClose,
	"file.new":                locales.ActionFileNew,
	"folder.open":             locales.ActionFolderOpen,
	"view.files":              locales.ActionViewFiles,
	"view.search":             locales.ActionViewSearch,
	"view.git":                locales.ActionViewGit,
	"panel.left":              locales.ActionPanelLeft,
	"panel.bottom":            locales.ActionPanelBottom,
	"terminal.toggle":         locales.ActionTerminalToggle,
	"terminal.new":            locales.ActionTerminalNew,
	"editor.find":             locales.ActionEditorFind,
	"editor.replace":          locales.ActionEditorReplace,
	"editor.split":            locales.ActionEditorSplit,
	"editor.moveToOtherGroup": locales.ActionMoveToOtherGroup,
	"editor.focusOtherGroup":  locales.ActionFocusOtherGroup,
	"nav.back":                locales.ActionNavBack,
	"nav.forward":             locales.ActionNavForward,
	"editor.suggest":          locales.ActionEditorSuggest,
	"editor.definition":       locales.ActionEditorDefinition,
	"git.commit":              locales.ActionGitCommit,
	"settings.open":           locales.ActionSettingsOpen,
	"tree.rename":             locales.ActionTreeRename,
	"tree.open":               locales.ActionTreeOpen,
	"tree.delete":             locales.ActionTreeDelete,
	"tree.newFile":            locales.ActionTreeNewFile,
	"tree.newFolder":          locales.ActionTreeNewFolder,
	"tree.collapseAll":        locales.ActionTreeCollapseAll,
}

// actionName is the name of action, its ID for one without a name yet.
func actionName(action string) string {
	if name := actionNames[action]; name != nil {
		return name()
	}
	return action
}

// comingSoon tells that an action's feature is still to come, rather than
// doing nothing.
func (w *Workbench) comingSoon() { w.toast(locales.ToastComingSoon()) }
