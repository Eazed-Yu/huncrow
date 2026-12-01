package colortheme

import "strings"

var builtinThemes = makeBuiltinThemes()

// Builtin returns all built-in themes in display order. The caller owns the
// returned slice and its schemes.
func Builtin() []Theme {
	return cloneThemes(builtinThemes)
}

func makeBuiltinThemes() []Theme {
	themes := []Theme{
		{ID: DefaultID, Name: "Huncrow", Light: huncrowLight, Dark: huncrowDark},
		{ID: "github", Name: "GitHub", Light: makeBuiltinScheme(false, githubLight), Dark: makeBuiltinScheme(true, githubDark)},
		{ID: "catppuccin", Name: "Catppuccin", Light: makeBuiltinScheme(false, catppuccinLatte), Dark: makeBuiltinScheme(true, catppuccinMocha)},
		{ID: "tokyo-night", Name: "Tokyo Night", Light: makeBuiltinScheme(false, tokyoNightDay), Dark: makeBuiltinScheme(true, tokyoNightDark)},
		{ID: "one", Name: "One", Light: makeBuiltinScheme(false, oneLight), Dark: makeBuiltinScheme(true, oneDarkPro)},
		{ID: "gruvbox", Name: "Gruvbox", Light: makeBuiltinScheme(false, gruvboxLight), Dark: makeBuiltinScheme(true, gruvboxDark)},
		{ID: "solarized", Name: "Solarized", Light: makeBuiltinScheme(false, solarizedLight), Dark: makeBuiltinScheme(true, solarizedDark)},
		{ID: "rose-pine", Name: "Rosé Pine", Light: makeBuiltinScheme(false, rosePineDawn), Dark: makeBuiltinScheme(true, rosePineDark)},
		{ID: "ayu", Name: "Ayu", Light: makeBuiltinScheme(false, ayuLight), Dark: makeBuiltinScheme(true, ayuMirage)},
		{ID: "everforest", Name: "Everforest", Light: makeBuiltinScheme(false, everforestLight), Dark: makeBuiltinScheme(true, everforestDark)},
		{ID: "vitesse", Name: "Vitesse", Light: makeBuiltinScheme(false, vitesseLight), Dark: makeBuiltinScheme(true, vitesseDark)},
		{ID: "dracula", Name: "Dracula", Dark: makeBuiltinScheme(true, dracula)},
		{ID: "nord", Name: "Nord", Dark: makeBuiltinScheme(true, nord)},
		{ID: "monokai-pro", Name: "Monokai Pro", Dark: makeBuiltinScheme(true, monokaiPro)},
		{ID: "kanagawa", Name: "Kanagawa", Dark: makeBuiltinScheme(true, kanagawa)},
		{ID: "night-owl", Name: "Night Owl", Dark: makeBuiltinScheme(true, nightOwl)},
		{ID: "quiet-light", Name: "Quiet Light", Light: makeBuiltinScheme(false, quietLight)},
	}
	for i := range themes {
		theme := &themes[i]
		theme.Source = "builtin"
		switch {
		case theme.Dark == nil:
			theme.Kind = KindLight
		case theme.Light == nil:
			theme.Kind = KindDark
		default:
			theme.Kind = KindDual
		}
	}
	return themes
}

type builtinPalette struct {
	base, chrome, elev, line, guide string
	text, text2, text3              string
	accent, accentText, onAccent    string
	syntax, ansi                    string
}

func makeBuiltinScheme(dark bool, p builtinPalette) *Scheme {
	color := mustBuiltinColor
	text, accent := color(p.text), color(p.accent)
	ansi := [16]Color(builtinColorList(p.ansi, 16))
	syntax := builtinColorList(p.syntax, 8)
	return &Scheme{
		Dark: dark, Base: color(p.base), Chrome: color(p.chrome), Elev: color(p.elev),
		Line: color(p.line), Guide: color(p.guide),
		Text: text, Text2: color(p.text2), Text3: color(p.text3),
		Hover: text.WithAlpha(0.08), Select: accent.WithAlpha(0.20), CurLine: text.WithAlpha(0.045),
		Accent: accent, AccentText: color(p.accentText), OnAccent: color(p.onAccent),
		Added: ansi[2], Modified: ansi[4], Deleted: ansi[1], ErrSoft: ansi[1].WithAlpha(0.10),
		Warning: ansi[3], WarnSoft: ansi[3].WithAlpha(0.12),
		Info: ansi[4], InfoSoft: ansi[4].WithAlpha(0.12),
		Hint: color(p.text3), HintSoft: color(p.text3).WithAlpha(0.10),
		Shadow: Color{A: 255},
		Syntax: Syntax{
			Keyword: syntax[0], Function: syntax[1], Type: syntax[2], String: syntax[3],
			Number: syntax[4], Comment: syntax[5], Punct: syntax[6], Field: syntax[7],
		},
		ANSI: ansi,
	}
}

func mustBuiltinColor(hex string) Color {
	color, ok := ParseHex(hex)
	if !ok {
		panic("invalid built-in color " + hex)
	}
	return color
}

func builtinColorList(values string, length int) []Color {
	hexes := strings.Fields(values)
	if len(hexes) != length {
		panic("wrong number of built-in colors in " + values)
	}
	colors := make([]Color, length)
	for i, hex := range hexes {
		colors[i] = mustBuiltinColor(hex)
	}
	return colors
}
