package colortheme

import "strconv"

type colorBinding struct {
	key     string
	field   *Color
	aliases []string
}

func schemeColorBindings(s *Scheme) []colorBinding {
	fields := []colorBinding{
		{"base", &s.Base, []string{"editor.background", "terminal.background"}},
		{"chrome", &s.Chrome, []string{"titleBar.activeBackground", "activityBar.background", "sideBar.background", "statusBar.background", "tab.inactiveBackground"}},
		{"elev", &s.Elev, []string{"editorWidget.background", "quickInput.background", "dropdown.background", "input.background", "surface.background", "panel.background"}},
		{"line", &s.Line, []string{"panel.border", "sideBar.border", "editorGroup.border", "contrastBorder", "editorIndentGuide.activeBackground1", "editorIndentGuide.activeBackground"}},
		{"guide", &s.Guide, []string{"editorIndentGuide.background1", "editorIndentGuide.background", "tree.indentGuidesStroke", "editorRuler.foreground"}},
		{"text", &s.Text, []string{"editor.foreground", "foreground", "terminal.foreground"}},
		{"text2", &s.Text2, []string{"descriptionForeground", "sideBar.foreground", "titleBar.inactiveForeground"}},
		{"text3", &s.Text3, []string{"editorLineNumber.foreground", "input.placeholderForeground", "disabledForeground", "list.deemphasizedForeground", "editorWhitespace.foreground"}},
		{"hover", &s.Hover, []string{"list.hoverBackground", "toolbar.hoverBackground"}},
		{"select", &s.Select, []string{"editor.selectionBackground", "list.activeSelectionBackground", "list.inactiveSelectionBackground", "selection.background"}},
		{"curLine", &s.CurLine, []string{"editor.lineHighlightBackground"}},
		{"accent", &s.Accent, []string{"focusBorder", "button.background", "editorCursor.foreground", "activityBar.activeBorder", "contrastActiveBorder"}},
		{"accentText", &s.AccentText, []string{"textLink.foreground", "list.highlightForeground", "activityBar.foreground"}},
		{"onAccent", &s.OnAccent, []string{"button.foreground", "badge.foreground"}},
		{"added", &s.Added, []string{"gitDecoration.addedResourceForeground", "editorGutter.addedBackground", "editorOverviewRuler.addedForeground"}},
		{"modified", &s.Modified, []string{"gitDecoration.modifiedResourceForeground", "editorGutter.modifiedBackground", "editorOverviewRuler.modifiedForeground"}},
		{"deleted", &s.Deleted, []string{"gitDecoration.deletedResourceForeground", "editorGutter.deletedBackground", "editorOverviewRuler.deletedForeground", "editorError.foreground", "errorForeground"}},
		{"errSoft", &s.ErrSoft, []string{"editorError.background", "inputValidation.errorBackground", "diffEditor.removedTextBackground"}},
		{"warning", &s.Warning, []string{"editorWarning.foreground", "problemsWarningIcon.foreground", "list.warningForeground"}},
		{"warnSoft", &s.WarnSoft, []string{"editorWarning.background", "inputValidation.warningBackground"}},
		{"info", &s.Info, []string{"editorInfo.foreground", "problemsInfoIcon.foreground", "editorOverviewRuler.infoForeground"}},
		{"infoSoft", &s.InfoSoft, []string{"editorInfo.background", "inputValidation.infoBackground"}},
		{"hint", &s.Hint, []string{"editorHint.foreground", "editorInlayHint.foreground"}},
		{"hintSoft", &s.HintSoft, []string{"editorInlayHint.background", "editorInlayHint.typeBackground", "editorInlayHint.parameterBackground"}},
		{"shadow", &s.Shadow, []string{"widget.shadow", "scrollbar.shadow"}},
		{"syntax.keyword", &s.Syntax.Keyword, nil},
		{"syntax.function", &s.Syntax.Function, nil},
		{"syntax.type", &s.Syntax.Type, nil},
		{"syntax.string", &s.Syntax.String, nil},
		{"syntax.number", &s.Syntax.Number, nil},
		{"syntax.comment", &s.Syntax.Comment, nil},
		{"syntax.punct", &s.Syntax.Punct, nil},
		{"syntax.field", &s.Syntax.Field, nil},
	}
	for i, name := range [...]string{
		"Black", "Red", "Green", "Yellow", "Blue", "Magenta", "Cyan", "White",
		"BrightBlack", "BrightRed", "BrightGreen", "BrightYellow", "BrightBlue", "BrightMagenta", "BrightCyan", "BrightWhite",
	} {
		fields = append(fields, colorBinding{"ansi." + strconv.Itoa(i), &s.ANSI[i], []string{"terminal.ansi" + name}})
	}
	return fields
}

// ApplyCustomizations returns an independently colored copy of s. A valid
// Huncrow key takes precedence over the VS Code aliases for the same field.
func ApplyCustomizations(s Scheme, overrides map[string]string) Scheme {
	if len(overrides) == 0 {
		return s
	}
	for _, field := range schemeColorBindings(&s) {
		if color, ok := ParseHex(overrides[field.key]); ok {
			*field.field = color
			continue
		}
		for _, alias := range field.aliases {
			if color, ok := ParseHex(overrides[alias]); ok {
				*field.field = color
				break
			}
		}
	}
	return s
}
