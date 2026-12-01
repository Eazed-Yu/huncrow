package colortheme

import "math"

var (
	black = Color{A: 255}
	white = Color{255, 255, 255, 255}
)

func inferVSCodeKind(colors map[string]Color) Kind {
	base, ok := colors["editor.background"]
	if !ok {
		base = colors["terminal.background"]
	}
	if base.A > 0 && strongestNeutral(base) == black {
		return KindLight
	}
	return KindDark
}

func (theme *vscodeThemeData) scheme(dark bool) Scheme {
	s := Scheme{Dark: dark}
	supplied := make(map[*Color]bool)
	for _, field := range schemeColorBindings(&s) {
		for _, alias := range field.aliases {
			if color, ok := theme.colors[alias]; ok {
				*field.field, supplied[field.field] = color, true
				break
			}
		}
	}
	fill := func(field *Color, fallback Color) {
		if !supplied[field] {
			*field = fallback
		}
	}
	fillVSCodeSurfaces(&s, fill)
	fillVSCodeDiagnostics(&s, fill)
	fillVSCodeANSI(&s, fill)
	applySyntaxColors(&s.Syntax, theme.textMate, theme.semantic)
	return s
}

func fillVSCodeSurfaces(s *Scheme, fill func(*Color, Color)) {
	fill(&s.Base, defaultVSCodeBase(s.Dark))
	base := colorOver(s.Base, defaultVSCodeBase(s.Dark))
	neutral := strongestNeutral(base)
	fill(&s.Chrome, mixColors(base, black, 0.06))
	fill(&s.Elev, mixColors(base, white, 0.05))
	fill(&s.Text, ensureContrast(mixColors(base, neutral, 0.90), base, 4.5))
	text := ensureContrast(s.Text, base, 4.5)
	fill(&s.Text2, ensureContrast(mixColors(text, base, 0.18), base, 4.5))
	fill(&s.Text3, ensureContrast(mixColors(text, base, 0.32), base, 4.5))
	fill(&s.Line, mixColors(base, text, 0.18))
	fill(&s.Guide, mixColors(base, text, 0.12))
	fill(&s.Hover, text.WithAlpha(0.07))
	fill(&s.CurLine, text.WithAlpha(0.04))
	fill(&s.Accent, Color{242, 169, 59, 255})
	accent := colorOver(s.Accent, base)
	fill(&s.AccentText, ensureContrast(accent, base, 4.5))
	fill(&s.OnAccent, ensureContrast(text, accent, 4.5))
	fill(&s.Select, accent.WithAlpha(0.20))
	fill(&s.Shadow, black)
}

func fillVSCodeDiagnostics(s *Scheme, fill func(*Color, Color)) {
	base := colorOver(s.Base, defaultVSCodeBase(s.Dark))
	fill(&s.Added, ensureContrast(Color{52, 149, 79, 255}, base, 4.5))
	fill(&s.Modified, ensureContrast(Color{61, 127, 208, 255}, base, 4.5))
	fill(&s.Deleted, ensureContrast(Color{211, 68, 66, 255}, base, 4.5))
	fill(&s.Warning, ensureContrast(Color{181, 123, 26, 255}, base, 4.5))
	fill(&s.Info, ensureContrast(s.Modified, base, 4.5))
	fill(&s.Hint, ensureContrast(s.Text3, base, 4.5))
	fill(&s.ErrSoft, s.Deleted.WithAlpha(0.10))
	fill(&s.WarnSoft, s.Warning.WithAlpha(0.12))
	fill(&s.InfoSoft, s.Info.WithAlpha(0.12))
	fill(&s.HintSoft, s.Hint.WithAlpha(0.10))
	s.Syntax = Syntax{
		Keyword:  ensureContrast(s.AccentText, base, 4.5),
		Function: ensureContrast(s.Info, base, 4.5),
		Type:     ensureContrast(Color{39, 137, 145, 255}, base, 4.5),
		String:   ensureContrast(s.Added, base, 4.5),
		Number:   ensureContrast(s.Deleted, base, 4.5),
		Comment:  ensureContrast(s.Text3, base, 4.5),
		Punct:    ensureContrast(s.Text2, base, 4.5),
		Field:    ensureContrast(s.Text, base, 4.5),
	}
}

func fillVSCodeANSI(s *Scheme, fill func(*Color, Color)) {
	base := colorOver(s.Base, defaultVSCodeBase(s.Dark))
	for i, hue := range [...]Color{
		{32, 32, 32, 255}, {208, 61, 65, 255}, {54, 151, 75, 255}, {183, 129, 28, 255},
		{60, 125, 209, 255}, {164, 77, 188, 255}, {38, 145, 155, 255}, {208, 208, 208, 255},
		{107, 107, 107, 255}, {247, 102, 106, 255}, {99, 197, 114, 255}, {231, 179, 70, 255},
		{103, 166, 245, 255}, {206, 128, 226, 255}, {94, 197, 207, 255}, white,
	} {
		fill(&s.ANSI[i], ensureContrast(mixColors(hue, colorOver(s.Text, base), 0.08), base, 4.5))
	}
}

func defaultVSCodeBase(dark bool) Color {
	if dark {
		return Color{20, 21, 23, 255}
	}
	return Color{252, 251, 248, 255}
}

func strongestNeutral(background Color) Color {
	light := luminance(background)
	if (light+0.05)/0.05 >= 1.05/(light+0.05) {
		return black
	}
	return white
}

func luminance(c Color) float64 {
	return 0.2126*linearSRGB(c.R) + 0.7152*linearSRGB(c.G) + 0.0722*linearSRGB(c.B)
}

func linearSRGB(channel uint8) float64 {
	s := float64(channel) / 255
	if s <= 0.04045 {
		return s / 12.92
	}
	return math.Pow((s+0.055)/1.055, 2.4)
}

func mixColors(a, b Color, amount float64) Color {
	blend := func(first, second uint8) uint8 {
		return uint8(math.Round(float64(first)*(1-amount) + float64(second)*amount))
	}
	return Color{blend(a.R, b.R), blend(a.G, b.G), blend(a.B, b.B), blend(a.A, b.A)}
}

// colorOver composites a straight-alpha color onto an opaque background.
func colorOver(foreground, background Color) Color {
	return mixColors(background, foreground.WithAlpha(1), float64(foreground.A)/255)
}

func contrastRatio(a, b float64) float64 {
	return (max(a, b) + 0.05) / (min(a, b) + 0.05)
}

func ensureContrast(foreground, background Color, minimum float64) Color {
	foreground = colorOver(foreground, background)
	bg := luminance(background)
	if contrastRatio(luminance(foreground), bg) >= minimum {
		return foreground
	}
	neutral := strongestNeutral(background)
	// Mix only as much as necessary to retain the original hue.
	low, high := 0, 255
	for low < high {
		mid := (low + high) / 2
		candidate := mixColors(foreground, neutral, float64(mid)/255)
		if contrastRatio(luminance(candidate), bg) >= minimum {
			high = mid
		} else {
			low = mid + 1
		}
	}
	return mixColors(foreground, neutral, float64(low)/255)
}
