package colortheme

import (
	"slices"
	"testing"
)

func TestRegistryUserOrderAndValidation(t *testing.T) {
	base := Builtin()
	light, dark := base[0].Light, base[0].Dark
	r := NewRegistry([]Theme{
		{ID: "user:z", Name: "Zebra", Kind: KindDual, Light: light, Dark: dark},
		{ID: "user:B", Name: "Alpha", Kind: KindLight, Light: light},
		{ID: "user:A", Name: "Alpha", Kind: KindDark, Dark: dark},
		{ID: "USER:z", Name: "Duplicate", Kind: KindLight, Light: light},
		{ID: "HUNCROW", Name: "Collision", Kind: KindLight, Light: light},
		{ID: "GITHUB", Name: "Collision", Kind: KindDark, Dark: dark},
		{ID: "empty-dual", Name: "Broken", Kind: KindDual, Light: light},
		{ID: "extra-side", Name: "Broken", Kind: KindDark, Light: light, Dark: dark},
		{ID: "unknown-kind", Name: "Broken", Kind: "invalid", Light: light},
		{ID: " ", Name: "Broken", Kind: KindLight, Light: light},
	})
	got := r.List()
	if len(got) != len(base)+3 {
		t.Fatalf("List contains %d themes; want %d", len(got), len(base)+3)
	}
	for i, theme := range base {
		if got[i].ID != theme.ID || got[i].Name != theme.Name || got[i].Source != "builtin" {
			t.Errorf("built-in %d = %s (%s, %s); want %s (%s, builtin)", i, got[i].ID, got[i].Name, got[i].Source, theme.ID, theme.Name)
		}
	}
	userIDs := []string{got[len(base)].ID, got[len(base)+1].ID, got[len(base)+2].ID}
	if want := []string{"user:A", "user:B", "user:z"}; !slices.Equal(userIDs, want) {
		t.Errorf("user theme order = %v; want %v", userIDs, want)
	}
	for id, wantName := range map[string]string{"HuNcRoW": "Huncrow", "github": "GitHub", "user:b": "Alpha", "USER:Z": "Zebra"} {
		if got, ok := r.Lookup(id); !ok || got.Name != wantName {
			t.Errorf("Lookup(%q) = %q, %v; want %q, true", id, got.Name, ok, wantName)
		}
	}
	for _, id := range []string{"empty-dual", "extra-side", "unknown-kind", " "} {
		if got, ok := r.Lookup(id); ok {
			t.Errorf("Lookup(%q) returned invalid user theme %v", id, got)
		}
	}
}

func TestRegistryOwnsIndependentSchemes(t *testing.T) {
	themes := Builtin()
	light, dark := *themes[0].Light, *themes[0].Dark
	input := []Theme{{ID: "user:alias", Kind: KindDual, Light: themes[0].Light, Dark: themes[0].Light}}
	r := NewRegistry(input)
	input[0].ID = "other"
	*themes[0].Light = Scheme{}
	*themes[0].Dark = Scheme{}

	alias, _ := r.Lookup("user:alias")
	if alias.Light == alias.Dark || *alias.Light != light || !alias.Dark.Dark {
		t.Fatal("registry did not copy and normalize the shared input schemes")
	}
	aliasDark := *alias.Dark
	alias.Dark.Text = Color{}
	alias, _ = r.Lookup("user:alias")
	if *alias.Light != light || *alias.Dark != aliasDark {
		t.Error("changing a user lookup result altered the registry")
	}

	listed := r.List()
	listed[0].ID = "other"
	*listed[0].Light = Scheme{}
	*listed[0].Dark = Scheme{}
	resolved := r.Resolve(DefaultID, ModeDark, false, nil)
	*resolved.Theme.Light = Scheme{}
	*resolved.Theme.Dark = Scheme{}
	resolved.Scheme = Scheme{}

	again, _ := r.Lookup(DefaultID)
	if *again.Light != light || *again.Dark != dark {
		t.Error("changing list and resolved themes altered the registry")
	}

	fresh := Builtin()
	if *fresh[0].Light != light || *fresh[0].Dark != dark {
		t.Error("changing one Builtin result altered later results")
	}
}

func TestRegistryResolve(t *testing.T) {
	r := NewRegistry(nil)
	for _, tc := range []struct {
		id         string
		mode       Mode
		systemDark bool
		wantID     string
		wantDark   bool
	}{
		{"", ModeSystem, false, DefaultID, false},
		{"absent", ModeSystem, true, DefaultID, true},
		{"GiThUb", ModeLight, true, "github", false},
		{"github", ModeDark, false, "github", true},
		{"github", ModeSystem, false, "github", false},
		{"github", ModeSystem, true, "github", true},
		{"dracula", ModeLight, false, "dracula", true},
		{"quiet-light", ModeDark, true, "quiet-light", false},
	} {
		got := r.Resolve(tc.id, tc.mode, tc.systemDark, nil)
		if got.Theme.ID != tc.wantID || got.Dark != tc.wantDark || got.Scheme.Dark != tc.wantDark {
			t.Errorf("Resolve(%q, %d, %v) = %q, dark %v/%v; want %q, dark %v",
				tc.id, tc.mode, tc.systemDark, got.Theme.ID, got.Dark, got.Scheme.Dark, tc.wantID, tc.wantDark)
		}
		want := got.Theme.Light
		if tc.wantDark {
			want = got.Theme.Dark
		}
		if want == nil || got.Scheme != *want {
			t.Errorf("Resolve(%q, %d, %v) did not return the selected scheme", tc.id, tc.mode, tc.systemDark)
		}
	}
}

func TestRegistryConcurrentResolve(t *testing.T) {
	r := NewRegistry(nil)
	for _, hex := range []string{"#abcdef", "#123456", "#cdf123"} {
		t.Run(hex, func(t *testing.T) {
			t.Parallel()
			want, _ := ParseHex(hex)
			got := r.Resolve(DefaultID, ModeDark, false, map[string]string{"editor.background": hex})
			if got.Scheme.Base != want || got.Theme.Dark.Base == want {
				t.Fatalf("Resolve applied %s to the wrong palette: scheme %s, theme %s", want.Hex(), got.Scheme.Base.Hex(), got.Theme.Dark.Base.Hex())
			}
			got.Theme.Dark.Base = want
			next := r.Resolve(DefaultID, ModeDark, false, nil)
			if next.Scheme.Base != (Color{0x14, 0x15, 0x17, 255}) {
				t.Error("changed palette leaked into another call")
			}
		})
	}
}
