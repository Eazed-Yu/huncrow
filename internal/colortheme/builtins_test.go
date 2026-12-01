package colortheme

import (
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"reflect"
	"strconv"
	"testing"
)

func TestBuiltinThemes(t *testing.T) {
	want := []struct {
		id, name string
		kind     Kind
	}{
		{"huncrow", "Huncrow", KindDual}, {"github", "GitHub", KindDual},
		{"catppuccin", "Catppuccin", KindDual}, {"tokyo-night", "Tokyo Night", KindDual},
		{"one", "One", KindDual}, {"gruvbox", "Gruvbox", KindDual},
		{"solarized", "Solarized", KindDual}, {"rose-pine", "Rosé Pine", KindDual},
		{"ayu", "Ayu", KindDual}, {"everforest", "Everforest", KindDual},
		{"vitesse", "Vitesse", KindDual}, {"dracula", "Dracula", KindDark},
		{"nord", "Nord", KindDark}, {"monokai-pro", "Monokai Pro", KindDark},
		{"kanagawa", "Kanagawa", KindDark}, {"night-owl", "Night Owl", KindDark},
		{"quiet-light", "Quiet Light", KindLight},
	}
	themes := Builtin()
	if len(themes) != len(want) {
		t.Fatalf("Builtin contains %d themes; want %d", len(themes), len(want))
	}
	for i, theme := range themes {
		t.Run(want[i].id, func(t *testing.T) {
			if theme.ID != want[i].id || theme.Name != want[i].name || theme.Kind != want[i].kind || theme.Source != "builtin" {
				t.Fatalf("theme %d = %s (%s, %s, %s); want %s (%s, %s, builtin)",
					i, theme.ID, theme.Name, theme.Kind, theme.Source, want[i].id, want[i].name, want[i].kind)
			}
			if (theme.Light == nil) != (theme.Kind == KindDark) || (theme.Dark == nil) != (theme.Kind == KindLight) {
				t.Fatalf("schemes of %s do not match kind %s", theme.ID, theme.Kind)
			}
			checkBuiltinSide(t, theme.Light, false)
			checkBuiltinSide(t, theme.Dark, true)
		})
	}
}

func checkBuiltinSide(t *testing.T, scheme *Scheme, dark bool) {
	t.Helper()
	if scheme == nil {
		return
	}
	if scheme.Dark != dark {
		t.Errorf("Scheme.Dark = %v; want %v", scheme.Dark, dark)
	}
	for field, color := range builtinTestSchemeColors(*scheme) {
		if color.A == 0 {
			t.Errorf("Dark=%v: %s has no visible color", dark, field)
		}
	}
	for i, color := range scheme.ANSI {
		if color.A != 255 {
			t.Errorf("Dark=%v: ANSI[%d] has alpha %d; want opaque", dark, i, color.A)
		}
	}
	bgContrast := builtinTestContrast(scheme.Base, scheme.Text)
	if bgContrast < 4.5 {
		t.Errorf("Dark=%v: Base/Text contrast %.2f is below 4.5", dark, bgContrast)
	}
	accentContrast := builtinTestContrast(scheme.Accent, scheme.OnAccent)
	if accentContrast < 4.5 {
		t.Errorf("Dark=%v: Accent/OnAccent contrast %.2f is below 4.5", dark, accentContrast)
	}
}

func builtinTestContrast(a, b Color) float64 {
	linear := func(channel uint8) float64 {
		v := float64(channel) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	luminance := func(c Color) float64 {
		return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func builtinTestSchemeColors(scheme Scheme) map[string]Color {
	colors := make(map[string]Color)
	collect := func(prefix string, v reflect.Value) {
		for i := range v.NumField() {
			if color, ok := v.Field(i).Interface().(Color); ok {
				colors[prefix+v.Type().Field(i).Name] = color
			}
		}
	}
	collect("", reflect.ValueOf(scheme))
	collect("Syntax.", reflect.ValueOf(scheme.Syntax))
	return colors
}

func TestHuncrowMatchesLegacyTheme(t *testing.T) {
	values := legacyThemeValues(t)
	brand := readLegacyColor(t, values["Brand"], Color{})
	huncrow := Builtin()[0]
	for name, scheme := range map[string]*Scheme{"Light": huncrow.Light, "Dark": huncrow.Dark} {
		t.Run(name, func(t *testing.T) {
			actual := builtinTestSchemeColors(*scheme)
			for field, value := range legacyPaletteExpressions(values[name]) {
				// ANSI is checked below. Graph is specific to the legacy palette.
				if field == "ANSI" || field == "Graph" {
					continue
				}
				want := readLegacyColor(t, value, brand)
				if got, ok := actual[field]; !ok || got != want {
					t.Errorf("%s = %s; want %s", field, got.Hex(), want.Hex())
				}
				delete(actual, field)
			}
			if len(actual) != 0 {
				t.Errorf("colors with no legacy match: %v", actual)
			}
			ansi := values[name+"ANSI"].(*ast.CompositeLit).Elts
			if len(ansi) != len(scheme.ANSI) {
				t.Fatalf("%sANSI has %d colors; want %d", name, len(ansi), len(scheme.ANSI))
			}
			for i, expr := range ansi {
				if want := readLegacyColor(t, expr, brand); scheme.ANSI[i] != want {
					t.Errorf("ANSI[%d] = %s; want %s", i, scheme.ANSI[i].Hex(), want.Hex())
				}
			}
		})
	}
}

func legacyThemeValues(t *testing.T) map[string]ast.Expr {
	t.Helper()
	values := make(map[string]ast.Expr)
	for _, path := range []string{"../theme/theme.go", "../theme/terminal.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if value, ok := n.(*ast.ValueSpec); ok {
				for i, expr := range value.Values {
					values[value.Names[i].Name] = expr
				}
			}
			return true
		})
	}
	return values
}

func legacyPaletteExpressions(v ast.Expr) map[string]ast.Expr {
	values := make(map[string]ast.Expr)
	for _, entry := range v.(*ast.CompositeLit).Elts {
		field := entry.(*ast.KeyValueExpr)
		switch name := field.Key.(*ast.Ident).Name; name {
		case "Dark":
			// Presence flags are tested independently in TestBuiltinThemes.
		case "Syntax":
			for _, entry := range field.Value.(*ast.CompositeLit).Elts {
				token := entry.(*ast.KeyValueExpr)
				values["Syntax."+token.Key.(*ast.Ident).Name] = token.Value
			}
		default:
			values[name] = field.Value
		}
	}
	return values
}

func readLegacyColor(t *testing.T, expr ast.Expr, brand Color) Color {
	t.Helper()
	if ident, ok := expr.(*ast.Ident); ok && ident.Name == "Brand" {
		return brand
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		t.Fatalf("expected a legacy color constructor, got %T", expr)
	}
	args := make([]string, len(call.Args))
	for i, arg := range call.Args {
		args[i] = arg.(*ast.BasicLit).Value
	}
	switch call.Fun.(*ast.SelectorExpr).Sel.Name {
	case "Hex":
		raw, err := strconv.Unquote(args[0])
		c, ok := ParseHex(raw)
		if err != nil || !ok {
			t.Fatalf("invalid legacy hex value %s", args[0])
		}
		return c
	case "RGB", "RGBA":
		channels := [3]uint8{}
		for i := range channels {
			value, err := strconv.ParseUint(args[i], 10, 8)
			if err != nil {
				t.Fatal(err)
			}
			channels[i] = uint8(value)
		}
		const opaque = 255
		alpha := uint8(opaque)
		if len(args) == 4 {
			f, err := strconv.ParseFloat(args[3], 32)
			if err != nil {
				t.Fatal(err)
			}
			// The pinned MyGo v0.10.0 RGBA rounds float32 alpha to a byte.
			alpha = uint8(float32(f)*opaque + 0.5)
		}
		return Color{channels[0], channels[1], channels[2], alpha}
	default:
		t.Fatalf("unexpected legacy color constructor %s", call.Fun.(*ast.SelectorExpr).Sel.Name)
		return Color{}
	}
}
