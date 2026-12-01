package colortheme

import (
	"maps"
	"testing"
)

func TestApplyCustomizations(t *testing.T) {
	scheme := *Builtin()[0].Dark
	original := scheme
	overrides := map[string]string{
		"base": "#abcdef", "editor.background": "#123456",
		"chrome": "invalid", "titleBar.activeBackground": "invalid", "statusBar.background": "#456789",
		"editorIndentGuide.background1": "#1234", "tree.indentGuidesStroke": "#abc",
		"ansi.2": "#00550000", "terminal.ansiGreen": "#123456", "terminal.ansiYellow": "#8c632b",
		"syntax.function": "#aabbcc", "syntax.comment": "not a color", "onAccent": "#111111",
		"ansi.16": "#ffffff", "unknown": "#ffffff",
	}
	before := maps.Clone(overrides)
	result := ApplyCustomizations(scheme, overrides)
	for name, test := range map[string]struct {
		got  Color
		want string
	}{
		"base": {result.Base, "#abcdef"}, "chrome": {result.Chrome, "#456789"},
		"guide": {result.Guide, "#11223344"}, "onAccent": {result.OnAccent, "#111111"},
		"ansi.2": {result.ANSI[2], "#00550000"}, "ansi.3": {result.ANSI[3], "#8c632b"},
		"function": {result.Syntax.Function, "#aabbcc"}, "comment": {result.Syntax.Comment, original.Syntax.Comment.Hex()},
	} {
		if test.got.Hex() != test.want {
			t.Errorf("%s = %s, want %s", name, test.got.Hex(), test.want)
		}
	}
	if !maps.Equal(overrides, before) || scheme != original || !result.Dark || result.Text != original.Text {
		t.Fatal("applying overrides mutated caller data or unrelated fields")
	}
}

func TestApplyCustomizationsBindsEveryColor(t *testing.T) {
	const value = "#721786aa"
	var scheme Scheme
	fields := schemeColorBindings(&scheme)
	overrides := make(map[string]string, len(fields))
	for _, field := range fields {
		if _, found := overrides[field.key]; found {
			t.Fatalf("duplicate native field %q", field.key)
		}
		overrides[field.key] = value
	}
	if len(overrides) != 49 {
		t.Fatalf("native color keys = %d, want 49", len(overrides))
	}
	result := ApplyCustomizations(scheme, overrides)
	for _, field := range schemeColorBindings(&result) {
		if field.field.Hex() != value {
			t.Errorf("native key %q did not override its field", field.key)
		}
	}
}
