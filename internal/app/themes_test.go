package app

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/colortheme"
	"github.com/Licoy/huncrow/internal/settings"
	"github.com/Licoy/huncrow/internal/theme"
)

func TestThemeFromSchemeMatchesHuncrow(t *testing.T) {
	reg := colortheme.NewRegistry(nil)

	lightRes := reg.Resolve(colortheme.DefaultID, colortheme.ModeLight, false, nil)
	gotLight := theme.FromScheme(lightRes.Scheme)
	if gotLight != theme.Light {
		t.Errorf("FromScheme(huncrow light) != theme.Light\ngot:  %+v\nwant: %+v", gotLight, theme.Light)
	}

	darkRes := reg.Resolve(colortheme.DefaultID, colortheme.ModeDark, true, nil)
	gotDark := theme.FromScheme(darkRes.Scheme)
	if gotDark != theme.Dark {
		t.Errorf("FromScheme(huncrow dark) != theme.Dark\ngot:  %+v\nwant: %+v", gotDark, theme.Dark)
	}

	// Custom ANSI colors flow through theme.Terminal, while zero ANSI falls back.
	dracula := theme.FromScheme(reg.Resolve("dracula", colortheme.ModeDark, true, nil).Scheme)
	tt := theme.Terminal(&dracula)
	if tt.Palette != [16]ui.Color(dracula.ANSI) {
		t.Errorf("theme.Terminal did not preserve custom ANSI palette")
	}
	if tt.Background != dracula.Base || tt.Foreground != dracula.Text || tt.Cursor != dracula.Accent {
		t.Errorf("theme.Terminal core colors mismatch: got bg=%v fg=%v cur=%v", tt.Background, tt.Foreground, tt.Cursor)
	}

	zeroANSI := theme.Dark
	zeroANSI.ANSI = theme.ANSI{}
	fallbackTT := theme.Terminal(&zeroANSI)
	if fallbackTT.Palette != [16]ui.Color(theme.DarkANSI) {
		t.Errorf("theme.Terminal with zero ANSI did not fall back to DarkANSI")
	}
}

func TestThemeApplyResolutionAndCustomizations(t *testing.T) {
	w := New(Options{})

	runApply := func(sysDark bool) (got *theme.Palette, of *theme.Palette) {
		var base *ui.Theme
		if sysDark {
			base = ui.DarkTheme()
		} else {
			base = ui.LightTheme()
		}
		tester := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(base)
			got = w.applyTheme(c)
			of = theme.Of(c)
		}, 800, 600)
		tester.Frame()
		return got, of
	}

	// 1. Default dual-mode theme follows ModeSystem (light & dark).
	w.mode = theme.ModeSystem
	w.set.ColorTheme = colortheme.DefaultID
	palLight, ofLight := runApply(false)
	if palLight.Dark || *palLight != theme.Light {
		t.Fatalf("ModeSystem+sysLight resolved Dark=%v, Base=%v; want Huncrow Light", palLight.Dark, palLight.Base)
	}
	if *ofLight != *palLight {
		t.Fatalf("theme.Of did not match applied palette")
	}
	palDark, ofDark := runApply(true)
	if !palDark.Dark || *palDark != theme.Dark {
		t.Fatalf("ModeSystem+sysDark resolved Dark=%v, Base=%v; want Huncrow Dark", palDark.Dark, palDark.Base)
	}
	if *ofDark != *palDark {
		t.Fatalf("theme.Of did not match applied dark palette")
	}

	// 2. Dual-mode explicit Light / Dark overrides system.
	w.mode = theme.ModeDark
	palForcedDark, _ := runApply(false)
	if !palForcedDark.Dark {
		t.Fatalf("ModeDark on dual theme should resolve dark")
	}
	w.mode = theme.ModeLight
	palForcedLight, _ := runApply(true)
	if palForcedLight.Dark {
		t.Fatalf("ModeLight on dual theme should resolve light")
	}

	// 3. Dark-only theme (Dracula) forces Dark even in ModeLight + light system.
	w.set.ColorTheme = "dracula"
	w.mode = theme.ModeLight
	draculaPal, draculaOf := runApply(false)
	if !draculaPal.Dark {
		t.Fatalf("Dracula should force Dark=true even in ModeLight")
	}
	if *draculaOf != *draculaPal {
		t.Fatalf("theme.Of should return Dracula palette after ApplyPalette")
	}
	resDrac, _ := w.resolveTheme(false)
	if src := desiredThemeSource(resDrac, theme.ModeLight); src != mygo.ThemeDark {
		t.Fatalf("desiredThemeSource(dracula) = %v; want ThemeDark", src)
	}

	// 4. Light-only theme (Quiet Light) forces Light even in ModeDark + dark system.
	w.set.ColorTheme = "quiet-light"
	w.mode = theme.ModeDark
	qlPal, qlOf := runApply(true)
	if qlPal.Dark {
		t.Fatalf("Quiet Light should force Dark=false even in ModeDark")
	}
	if *qlOf != *qlPal {
		t.Fatalf("theme.Of should return Quiet Light palette after ApplyPalette")
	}
	resQL, _ := w.resolveTheme(true)
	if src := desiredThemeSource(resQL, theme.ModeDark); src != mygo.ThemeLight {
		t.Fatalf("desiredThemeSource(quiet-light) = %v; want ThemeLight", src)
	}

	// 5. workbench.colorCustomizations overrides apply immediately.
	w.set.ColorTheme = "tokyo-night"
	w.mode = theme.ModeDark
	w.set.ColorCustomizations = map[string]string{
		"accent":            "#ff00aa",
		"editor.background": "#101112",
	}
	customPal, customOf := runApply(true)
	wantAccent := ui.Hex("#ff00aa")
	wantBase := ui.Hex("#101112")
	if customPal.Accent != wantAccent || customPal.Base != wantBase {
		t.Fatalf("customizations not applied: accent=%v base=%v", customPal.Accent, customPal.Base)
	}
	if customOf.Accent != wantAccent || customOf.Base != wantBase {
		t.Fatalf("theme.Of did not reflect customizations: accent=%v base=%v", customOf.Accent, customOf.Base)
	}
}

func TestThemeEditorTerminalMarkdownUpdate(t *testing.T) {
	w := New(Options{})
	w.mode = theme.ModeDark
	w.set.ColorTheme = colortheme.DefaultID

	_, p1 := w.resolveTheme(true)
	ed1 := w.editorTheme(p1)
	ed1Again := w.editorTheme(p1)
	if ed1 != ed1Again {
		t.Fatalf("editorTheme should reuse cached pointer for unchanged palette")
	}
	tm1 := w.terminalTheme(p1)
	tm1Again := w.terminalTheme(p1)
	if tm1 != tm1Again {
		t.Fatalf("terminalTheme should reuse cached pointer for unchanged palette")
	}
	md1 := w.markdownTheme(p1)
	md1Again := w.markdownTheme(p1)
	if md1 != md1Again {
		t.Fatalf("markdownTheme should reuse cached pointer for unchanged palette")
	}

	// Switch to Dracula (still Dark=true, so Dark bool alone wouldn't catch it!).
	w.setColorTheme("dracula")
	_, p2 := w.resolveTheme(true)
	ed2 := w.editorTheme(p2)
	tm2 := w.terminalTheme(p2)
	md2 := w.markdownTheme(p2)

	if ed2 == ed1 || ed2.Background != p2.Base {
		t.Fatalf("editorTheme did not update on theme switch: bg=%v want=%v", ed2.Background, p2.Base)
	}
	if tm2 == tm1 || tm2.Background != p2.Base || tm2.Palette != [16]ui.Color(p2.ANSI) {
		t.Fatalf("terminalTheme did not update on theme switch: bg=%v want=%v", tm2.Background, p2.Base)
	}
	if md2 == md1 || md2.CodeBlockBackground != p2.Chrome || md2.Link != p2.AccentText {
		t.Fatalf("markdownTheme did not update on theme switch: codeBg=%v want=%v", md2.CodeBlockBackground, p2.Chrome)
	}
}

func TestThemeCloneSettingsAndFiltering(t *testing.T) {
	s := settings.Defaults()
	s.ColorCustomizations = map[string]string{"accent": "#112233"}
	cloned := cloneSettings(s)
	cloned.ColorCustomizations["accent"] = "#445566"
	if s.ColorCustomizations["accent"] != "#112233" {
		t.Fatalf("cloneSettings aliased ColorCustomizations")
	}

	userTheme := colortheme.Theme{
		ID:       "my-custom",
		Name:     "My Custom",
		Source:   "custom",
		Kind:     colortheme.KindDark,
		Dark:     colortheme.Builtin()[0].Dark,
		FilePath: "/tmp/themes/my-custom.json",
	}
	reg := colortheme.NewRegistry([]colortheme.Theme{userTheme})
	all := reg.List()

	if len(filterThemes(all, themeFilterAll)) != len(all) {
		t.Errorf("themeFilterAll dropped themes")
	}
	for _, th := range filterThemes(all, themeFilterDual) {
		if th.Kind != colortheme.KindDual {
			t.Errorf("themeFilterDual returned non-dual %q", th.ID)
		}
	}
	for _, th := range filterThemes(all, themeFilterDark) {
		if th.Kind != colortheme.KindDark {
			t.Errorf("themeFilterDark returned non-dark %q", th.ID)
		}
	}
	for _, th := range filterThemes(all, themeFilterLight) {
		if th.Kind != colortheme.KindLight {
			t.Errorf("themeFilterLight returned non-light %q", th.ID)
		}
	}
	custom := filterThemes(all, themeFilterCustom)
	if len(custom) != 1 || custom[0].ID != "my-custom" {
		t.Errorf("themeFilterCustom = %+v; want [my-custom]", custom)
	}

	// Verify omnibar picker items helper.
	w := New(Options{})
	w.themes.reg = reg
	w.set.ColorTheme = "dracula"
	items := w.themePickerOmniItems("drac")
	if len(items) == 0 || items[0].title != "Dracula" || !items[0].on {
		t.Fatalf("themePickerOmniItems(drac) = %+v; want active Dracula first", items)
	}
	allItems := w.themePickerOmniItems("")
	if len(allItems) != len(all) {
		t.Fatalf("themePickerOmniItems('') count = %d; want %d", len(allItems), len(all))
	}
}

func TestThemeGalleryViewBuildsCleanly(t *testing.T) {
	w := New(Options{UserData: t.TempDir()})
	w.page.cat = catAppearance

	for _, dark := range []bool{false, true} {
		if dark {
			w.mode = theme.ModeDark
		} else {
			w.mode = theme.ModeLight
		}
		for _, cat := range []int{themeFilterAll, themeFilterDual, themeFilterDark, themeFilterLight, themeFilterCustom} {
			w.themes.filterCat = cat
			tester := ui.NewTester(func(c *ui.Context) {
				p := w.applyTheme(c)
				w.settingsView(c, p)
			}, 1000, 720)
			tester.Frame()
			tester.Frame()
		}
	}
}
