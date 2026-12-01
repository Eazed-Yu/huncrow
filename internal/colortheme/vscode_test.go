package colortheme

import (
	"fmt"
	"io/fs"
	"path"
	"strings"
	"testing"
)

func TestVSCodeThemeKinds(t *testing.T) {
	for _, test := range []struct {
		name, data, uiTheme string
		kind                Kind
	}{
		{"explicit light", `{"type":"light","colors":{"editor.background":"#000"}}`, "vs-dark", KindLight},
		{"explicit dark", `{"type":"dark","colors":{"editor.background":"#fff"}}`, "vs", KindDark},
		{"high contrast black", `{"type":"hc-black"}`, "", KindDark},
		{"high contrast light", `{"uiTheme":"hc-light"}`, "", KindLight},
		{"manifest white", `{"colors":{"editor.background":"#121212"}}`, "vs", KindLight},
		{"manifest hc-black", `{"colors":{}}`, "hc-black", KindDark},
		{"luminance green", `{"colors":{"editor.background":"#00a000"}}`, "", KindLight},
		{"luminance blue", `{"colors":{"editor.background":"#0000ff"}}`, "", KindDark},
		{"default dark", `{"tokenColors":[]}`, "", KindDark},
	} {
		t.Run(test.name, func(t *testing.T) {
			theme, err := parseVSCode([]byte(test.data), "theme.json", "Theme", test.uiTheme, nil)
			if err != nil {
				t.Fatal(err)
			}
			if theme.Name != "Theme" || theme.Source != "vscode" || theme.Kind != test.kind {
				t.Fatalf("theme metadata = %+v", theme)
			}
			if test.kind == KindLight && (theme.Light == nil || theme.Light.Dark || theme.Dark != nil) {
				t.Fatalf("invalid light theme: %+v", theme)
			}
			if test.kind == KindDark && (theme.Dark == nil || !theme.Dark.Dark || theme.Light != nil) {
				t.Fatalf("invalid dark theme: %+v", theme)
			}
		})
	}
}

func TestVSCodeMergesIncludesAndSyntax(t *testing.T) {
	const source = `{
		"include": "parts/base.json",
		"name": " Accent Theme ", "author": "Example",
		"colors": {
			"editor.background":"#181818", "editor.foreground":"inherited on invalid",
			"descriptionForeground":"default", "list.hoverBackground":"#1230",
			"editorIndentGuide.background1":"#1234", "editorIndentGuide.background":"#f00",
			"editorIndentGuide.activeBackground1":"#2345", "editor.selectionBackground":"#01020304",
			"terminal.ansiBrightCyan":"#abcdef40",
		},
		"tokenColors": [
			{"scope":"keyword", "settings":{"foreground":"#ff0000"}},
			{"scope":"source.go keyword.control.loop", "settings":{"foreground":"#333333"}},
			{"scope":["string.quoted, constant.numeric", "entity.name.type.struct"], "settings":{"foreground":"#444444","fontSize":20}},
			{"scope":"keyword.operator", "settings":{"foreground":"#555555"}},
			{"scope":"commentary, stringy.quoted", "settings":{"foreground":"#ff0000"}},
		],
		"semanticTokenColors": {
			"function": {"foreground":"#666666", "bold":true},
			"function:go": "#ff0000", "function": "#777777",
			"comment": "#888888", "property": "#999999", "keyword": "#ff0000",
		},
	}`
	read := vscodeTestReader(map[string]string{
		"themes/parts/base.json": `{
			"include":"../shared.json", "type":"hc-black",
			"colors":{"editor.background":"#123456","descriptionForeground":"#ff0000"},
			"tokenColors":[
				{"scope":"keyword.control.flow", "settings":{"foreground":"#111111"}},
				{"scope":"keyword.control", "settings":{"foreground":"#222222"}},
			],
			"semanticTokenColors":{"function":"#000000"}
		}`,
		"themes/shared.json": `{"name":"Base", "colors":{"editor.foreground":"#1112","titleBar.activeBackground":"#283040","terminal.ansiRed":"#123456"}}`,
	})
	theme, err := parseVSCode([]byte(source), "themes/root.json", "fallback", "", read)
	if err != nil {
		t.Fatal(err)
	}
	if theme.Name != "Accent Theme" || theme.Author != "Example" || theme.Kind != KindDark {
		t.Fatalf("theme metadata = %+v", theme)
	}
	s := theme.Dark
	for field, pair := range map[string]struct {
		got  Color
		want string
	}{
		"base": {s.Base, "#181818"}, "text": {s.Text, "#11111122"}, "chrome": {s.Chrome, "#283040"},
		"hover": {s.Hover, "#11223300"}, "guide": {s.Guide, "#11223344"},
		"line": {s.Line, "#22334455"}, "select": {s.Select, "#01020304"},
		"ansi.1": {s.ANSI[1], "#123456"}, "ansi.14": {s.ANSI[14], "#abcdef40"},
		"keyword": {s.Syntax.Keyword, "#333333"}, "type": {s.Syntax.Type, "#444444"},
		"string": {s.Syntax.String, "#444444"}, "number": {s.Syntax.Number, "#444444"},
		"punct": {s.Syntax.Punct, "#555555"}, "function": {s.Syntax.Function, "#777777"},
		"comment": {s.Syntax.Comment, "#888888"}, "field": {s.Syntax.Field, "#999999"},
	} {
		if pair.got.Hex() != pair.want {
			t.Errorf("%s = %s, want %s", field, pair.got.Hex(), pair.want)
		}
	}
	if s.Text2.Hex() == "#ff0000" {
		t.Fatalf("reset color did not remove inherited descriptionForeground: %s", s.Text2.Hex())
	}
}

func TestVSCodeSynthesizesReadableColors(t *testing.T) {
	for _, background := range []string{"#090f15", "#787878", "#f7e9dd", "#fbfaf980"} {
		t.Run(background, func(t *testing.T) {
			const accent = "#af63c749"
			source := fmt.Sprintf(`{"colors":{"editor.background":%q,"focusBorder":%q}}`, background, accent)
			theme, err := parseVSCode([]byte(source), "theme.json", "Theme", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			s := theme.Light
			if theme.Kind == KindDark {
				s = theme.Dark
			}
			if s.Base.Hex() != background || s.Accent.Hex() != accent {
				t.Fatalf("explicit base and accent = %s, %s", s.Base.Hex(), s.Accent.Hex())
			}
			base := colorOver(s.Base, defaultVSCodeBase(s.Dark))
			for name, color := range map[string]Color{
				"text": s.Text, "text2": s.Text2, "text3": s.Text3, "accentText": s.AccentText,
				"syntax.keyword": s.Syntax.Keyword, "syntax.comment": s.Syntax.Comment, "syntax.string": s.Syntax.String,
			} {
				assertVSCodeContrast(t, name, color, base, 4.5)
			}
			assertVSCodeContrast(t, "onAccent", s.OnAccent, colorOver(s.Accent, base), 4.5)
			for i, color := range s.ANSI {
				assertVSCodeContrast(t, fmt.Sprintf("ansi.%d", i), color, base, 4.5)
			}
			if !(s.ANSI[1].R > s.ANSI[1].G && s.ANSI[2].G > s.ANSI[2].R && s.ANSI[4].B > s.ANSI[4].R) {
				t.Errorf("fallback ANSI colors don't preserve red, green and blue: %v", s.ANSI)
			}
			for _, field := range schemeColorBindings(s) {
				if field.field.A == 0 {
					t.Errorf("unfilled %s", field.key)
				}
			}
		})
	}
}

func TestVSCodeRejectsInvalidThemesAndReferences(t *testing.T) {
	for _, data := range []string{`null`, `{}`, `[]`, `{"name":"unrelated"}`, `{"colors":["#112233"]}`, `{"tokenColors":5}`, `{"semanticTokenColors":[]}`} {
		if _, err := parseVSCode([]byte(data), "x.json", "X", "", nil); err == nil {
			t.Errorf("accepted %s as a theme", data)
		}
	}
	const first = `{"include":"sub/next.json"}`
	read := vscodeTestReader(map[string]string{
		"root.json": first, "sub/next.json": `{"include":".././root.json"}`,
	})
	if _, err := parseVSCode([]byte(first), "root.json", "X", "", read); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("include cycle error = %v", err)
	}
	depth := 0
	read = func(location, reference string) ([]byte, string, error) {
		depth++
		return []byte(first), fmt.Sprintf("next-%d.json", depth), nil
	}
	if _, err := parseVSCode([]byte(first), "root.json", "X", "", read); err == nil || !strings.Contains(err.Error(), "include depth") {
		t.Fatalf("include depth error = %v", err)
	}
	if _, err := parseVSCode([]byte(first), "root.json", "X", "", vscodeTestReader(nil)); err == nil || !strings.Contains(err.Error(), "sub/next.json") {
		t.Fatalf("missing include error = %v", err)
	}
}

func vscodeTestReader(files map[string]string) vscodeReferenceReader {
	return func(location, reference string) ([]byte, string, error) {
		resolved := path.Join(path.Dir(location), reference)
		if data, ok := files[resolved]; ok {
			return []byte(data), resolved, nil
		}
		return nil, "", fs.ErrNotExist
	}
}

func assertVSCodeContrast(t *testing.T, field string, foreground, background Color, minimum float64) {
	t.Helper()
	if ratio := contrastRatio(luminance(colorOver(foreground, background)), luminance(background)); ratio < minimum {
		t.Errorf("%s = %s on %s, contrast %.3f < %.1f", field, foreground.Hex(), background.Hex(), ratio, minimum)
	}
}
