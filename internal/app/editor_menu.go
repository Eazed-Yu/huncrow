package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/keymap"
	"github.com/Licoy/huncrow/locales"
)

// editorContextMenuEntries builds Huncrow's custom-drawn context menu for
// t's code editor, matching MyGo's built-in editor commands plus workbench
// split and file actions.
func (w *Workbench) editorContextMenuEntries(t *docTab) []menuEntry {
	if t == nil || t.st == nil {
		return nil
	}
	st := t.st
	ro := st.ReadOnly
	mod := w.editorModFlag()
	hasSel := editorHasNonEmptySelection(st)

	runCmd := func(cmd editor.Command) func() {
		return func() { st.Run(cmd) }
	}

	var entries []menuEntry
	if st.OnDefinition != nil {
		defKey := w.shortcut("editor.definition").Text
		if defKey == "" {
			defKey = w.editorShortcut(0, "f12")
		}
		entries = append(entries,
			menuEntry{
				Icon:     icons.CodeFile,
				Label:    locales.ActionEditorDefinition(),
				Shortcut: defKey,
				Do:       runCmd(editor.GoToDefinition),
			},
			menuEntry{Sep: true},
		)
	}

	entries = append(entries,
		menuEntry{
			Icon:     icons.Edit,
			Label:    editorMenuCut(),
			Shortcut: w.editorShortcut(mod, "x"),
			Disabled: ro,
			Do:       runCmd(editor.Cut),
		},
		menuEntry{
			Icon:     icons.Copy,
			Label:    editorMenuCopy(),
			Shortcut: w.editorShortcut(mod, "c"),
			Do:       runCmd(editor.Copy),
		},
		menuEntry{
			Icon:     icons.OpenFile,
			Label:    editorMenuPaste(),
			Shortcut: w.editorShortcut(mod, "v"),
			Disabled: ro,
			Do:       runCmd(editor.Paste),
		},
		menuEntry{Sep: true},
		menuEntry{
			Icon:     icons.ReplaceAll,
			Label:    editorMenuSelectAll(),
			Shortcut: w.editorShortcut(mod, "a"),
			Do:       runCmd(editor.SelectAll),
		},
	)

	if !ro {
		entries = append(entries, menuEntry{
			Icon:     icons.Code,
			Label:    editorMenuToggleComment(),
			Shortcut: w.editorShortcut(mod, "/"),
			Do:       runCmd(editor.ToggleComment),
		})
	}

	entries = append(entries, menuEntry{
		Icon:  icons.KindText,
		Label: editorMenuSelection(),
		Sub: []menuEntry{
			{
				Label:    editorMenuSelectNextOccurrence(),
				Shortcut: w.editorShortcut(mod, "d"),
				Do:       runCmd(editor.SelectNext),
			},
			{
				Label:    editorMenuSelectAllOccurrences(),
				Shortcut: w.editorShortcut(keymap.Shift|mod, "l"),
				Do:       runCmd(editor.SelectAllMatches),
			},
			{
				Label: editorMenuExpandSelection(),
				Do:    runCmd(editor.SelectLarger),
			},
			{
				Label:    editorMenuSplitIntoLines(),
				Disabled: !hasSel,
				Do:       runCmd(editor.SplitSelectionIntoLines),
			},
		},
	})

	if !ro {
		entries = append(entries, menuEntry{
			Icon:  icons.FontFamily,
			Label: editorMenuTransform(),
			Sub: []menuEntry{
				{Label: editorMenuUppercase(), Do: runCmd(editor.Uppercase)},
				{Label: editorMenuLowercase(), Do: runCmd(editor.Lowercase)},
				{Label: editorMenuTitleCase(), Do: runCmd(editor.TitleCase)},
				{Label: editorMenuSnakeCase(), Do: runCmd(editor.SnakeCase)},
				{Label: editorMenuKebabCase(), Do: runCmd(editor.KebabCase)},
				{Label: editorMenuCamelCase(), Do: runCmd(editor.CamelCase)},
				{Label: editorMenuPascalCase(), Do: runCmd(editor.PascalCase)},
				{Sep: true},
				{Label: editorMenuSortLines(), Do: runCmd(editor.SortLines)},
				{Label: editorMenuReverseLines(), Do: runCmd(editor.ReverseLines)},
				{Label: editorMenuUniqueLines(), Do: runCmd(editor.UniqueLines)},
				{Label: editorMenuJoinLines(), Do: runCmd(editor.JoinLines)},
				{Label: editorMenuTrimTrailingWhitespace(), Do: runCmd(editor.TrimTrailingWhitespace)},
			},
		})
	}

	if !st.NoFolding {
		entries = append(entries, menuEntry{
			Icon:  icons.CollapseAll,
			Label: editorMenuFolding(),
			Sub: []menuEntry{
				{Label: editorMenuFold(), Do: runCmd(editor.Fold)},
				{Label: editorMenuUnfold(), Do: runCmd(editor.Unfold)},
				{Label: editorMenuFoldAll(), Do: runCmd(editor.FoldAll)},
				{Label: editorMenuUnfoldAll(), Do: runCmd(editor.UnfoldAll)},
			},
		})
	}

	tabID := t.id
	tabGroup := t.group
	canMove := w.splitOpen || len(w.groupTabs(tabGroup)) > 1
	entries = append(entries,
		menuEntry{Sep: true},
		menuEntry{
			Icon:     icons.SplitEditor,
			Label:    editorMenuSplitRight(),
			Shortcut: w.shortcut("editor.split").Text,
			Do:       func() { w.splitTab(tabID) },
		},
		menuEntry{
			Icon:     icons.ArrowRight,
			Label:    splitLabelMoveOtherGroup(),
			Shortcut: w.shortcut("editor.moveToOtherGroup").Text,
			Disabled: !canMove,
			Do:       func() { w.moveTabToOtherGroup(tabID) },
		},
	)
	if w.splitOpen {
		entries = append(entries, menuEntry{
			Icon:  icons.Close,
			Label: splitLabelCloseGroup(),
			Do:    func() { w.closeGroup(tabGroup) },
		})
	}

	if file := t.file(); file != "" {
		inWorkspace := w.ws != nil && inside(file, w.ws.Root())
		entries = append(entries,
			menuEntry{Sep: true},
			menuEntry{
				Icon:     icons.Focus,
				Label:    locales.ActionRevealInFiles(),
				Disabled: !inWorkspace,
				Do:       func() { w.revealPath(file) },
			},
			menuEntry{
				Icon:  icons.FolderOpen,
				Label: w.revealLabel(),
				Do:    func() { mygo.Shell.ShowItemInFolder(file) },
			},
			menuEntry{
				Icon:  icons.Copy,
				Label: locales.ActionCopyPath(),
				Do:    func() { w.services.WriteClipboard(file) },
			},
			menuEntry{
				Icon:  icons.Copy,
				Label: locales.ActionCopyRelativePath(),
				Do:    func() { w.services.WriteClipboard(w.relPath(file)) },
			},
		)
	}

	return entries
}

func editorHasNonEmptySelection(st *editor.State) bool {
	for _, s := range st.Selections() {
		if s.Anchor != s.Head {
			return true
		}
	}
	return false
}

func (w *Workbench) editorModFlag() keymap.Mods {
	if w.goos == "darwin" {
		return keymap.Meta
	}
	return keymap.Ctrl
}

func (w *Workbench) editorShortcut(mods keymap.Mods, code string) string {
	return keymap.Format(keymap.Chord{{Mods: mods, Code: code}}, w.goos)
}

// Editor context menu label helpers.
// TODO(i18n): replace with locales.* once the coordinator adds these keys to locales/*.json.
func editorMenuCut() string                    { return "Cut" }
func editorMenuCopy() string                   { return "Copy" }
func editorMenuPaste() string                  { return "Paste" }
func editorMenuSelectAll() string              { return "Select All" }
func editorMenuToggleComment() string          { return "Toggle Comment" }
func editorMenuSelection() string              { return "Selection" }
func editorMenuSelectNextOccurrence() string   { return "Select Next Occurrence" }
func editorMenuSelectAllOccurrences() string   { return "Select All Occurrences" }
func editorMenuExpandSelection() string        { return "Expand Selection" }
func editorMenuSplitIntoLines() string         { return "Split Into Lines" }
func editorMenuTransform() string              { return "Transform" }
func editorMenuUppercase() string              { return "Uppercase" }
func editorMenuLowercase() string              { return "Lowercase" }
func editorMenuTitleCase() string              { return "Title Case" }
func editorMenuSnakeCase() string              { return "Snake Case" }
func editorMenuKebabCase() string              { return "Kebab Case" }
func editorMenuCamelCase() string              { return "Camel Case" }
func editorMenuPascalCase() string             { return "Pascal Case" }
func editorMenuSortLines() string              { return "Sort Lines" }
func editorMenuReverseLines() string           { return "Reverse Lines" }
func editorMenuUniqueLines() string            { return "Unique Lines" }
func editorMenuJoinLines() string              { return "Join Lines" }
func editorMenuTrimTrailingWhitespace() string { return "Trim Trailing Whitespace" }
func editorMenuFolding() string                { return "Folding" }
func editorMenuFold() string                   { return "Fold" }
func editorMenuUnfold() string                 { return "Unfold" }
func editorMenuFoldAll() string                { return "Fold All" }
func editorMenuUnfoldAll() string              { return "Unfold All" }
func editorMenuSplitRight() string             { return "Split Right" }
