package colortheme

import "testing"

const exampleTextMateTheme = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
  <dict>
    <key>name</key><string>Legacy &amp; Modern</string>
    <key>author</key><string>Example</string>
    <key>settings</key>
    <array>
      <dict>
        <key>settings</key>
        <dict>
          <key>foreground</key><string>#234567</string>
          <key>background</key><string>#f8f9fa</string>
          <key>selection</key><string>#3334</string>
          <key>caret</key><string>#abcdef</string>
        </dict>
      </dict>
      <dict>
        <key>scope</key><string>support.function, entity.name.function</string>
        <key>settings</key><dict><key>foreground</key><string>#334455</string></dict>
      </dict>
      <dict>
        <key>scope</key><array><string>variable.other.property</string><string>comment.line</string></array>
        <key>settings</key><dict><key>foreground</key><string>#445566</string></dict>
      </dict>
    </array>
  </dict>
</plist>`

func TestVSCodeLoadsTextMateThemes(t *testing.T) {
	for _, test := range []struct {
		name, data, expectedName, expectedBase string
	}{
		{"direct", "\xef\xbb\xbf" + exampleTextMateTheme, "Legacy & Modern", "#f8f9fa"},
		{"include", `{"include":"parts/rules.tmTheme"}`, "fallback", "#f8f9fa"},
		{"token path", `{"tokenColors":"parts/rules.tmTheme","colors":{"editor.background":"#fff"}}`, "fallback", "#ffffff"},
	} {
		t.Run(test.name, func(t *testing.T) {
			read := vscodeTestReader(map[string]string{"themes/parts/rules.tmTheme": exampleTextMateTheme})
			theme, err := parseVSCode([]byte(test.data), "themes/entry", "fallback", "", read)
			if err != nil {
				t.Fatal(err)
			}
			if theme.Name != test.expectedName || theme.Kind != KindLight {
				t.Fatalf("theme metadata = %+v", theme)
			}
			if test.name == "direct" && theme.Author != "Example" {
				t.Fatalf("author = %q", theme.Author)
			}
			s := theme.Light
			if s.Base.Hex() != test.expectedBase || s.Text.Hex() != "#234567" || s.Select.Hex() != "#33333344" || s.Accent.Hex() != "#abcdef" {
				t.Fatalf("legacy palette = %+v", s)
			}
			if s.Syntax.Function.Hex() != "#334455" || s.Syntax.Field.Hex() != "#445566" || s.Syntax.Comment.Hex() != "#445566" {
				t.Fatalf("legacy syntax = %+v", s.Syntax)
			}
		})
	}
	if _, err := parseVSCode([]byte(`<plist><dict><key>settings</key><string>invalid</string></dict></plist>`), "broken.tmTheme", "fallback", "", nil); err == nil {
		t.Fatal("accepted an invalid TextMate theme")
	}
}

func TestVSCodeLoadsLegacyJSONRules(t *testing.T) {
	theme, err := parseVSCode([]byte(`{"settings":[
		{"settings":{"background":"#f0f0f0","foreground":"#123456","caret":"#aabbaa"}},
		{"scope":"punctuation.separator","settings":{"foreground":"#345678"}}
	]}`), "legacy.json", "Legacy", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if theme.Light == nil || theme.Light.Text.Hex() != "#123456" || theme.Light.Accent.Hex() != "#aabbaa" || theme.Light.Syntax.Punct.Hex() != "#345678" {
		t.Fatalf("legacy JSON = %+v", theme)
	}
}
