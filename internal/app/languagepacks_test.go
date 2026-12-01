package app

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/i18n"

	"github.com/Licoy/huncrow/internal/langpack"
	"github.com/Licoy/huncrow/locales"
)

func TestLocaleChoices(t *testing.T) {
	for _, tc := range []struct {
		name, saved string
		packs       []langpack.Pack
		want        []localeChoice
	}{
		{
			name: "builtins and system",
			want: []localeChoice{{tag: "", selected: true}, {tag: "en"}, {tag: "zh-Hans"}, {tag: "zh-Hant"}},
		},
		{
			name: "external tags follow builtins in tag order", saved: "FR",
			packs: []langpack.Pack{{Tag: "fr"}, {Tag: "de"}},
			want: []localeChoice{{tag: ""}, {tag: "en"}, {tag: "zh-Hans"}, {tag: "zh-Hant"},
				{tag: "de"}, {tag: "fr", selected: true}},
		},
		{
			name: "unavailable setting keeps its original spelling", saved: "PT-br",
			packs: []langpack.Pack{{Tag: "fr"}},
			want: []localeChoice{{tag: ""}, {tag: "en"}, {tag: "zh-Hans"}, {tag: "zh-Hant"},
				{tag: "fr"}, {tag: "PT-br", selected: true, unavailable: true}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := Workbench{opts: Options{LangPacks: langpack.Result{Packs: tc.packs}}}
			w.set.Locale = tc.saved
			got := w.localeChoices()
			if !slices.Equal(got, tc.want) {
				t.Fatalf("locale choices = %+v, want %+v", got, tc.want)
			}
			for _, choice := range got {
				if choice.unavailable && choice.label() != locales.LocaleUnavailable(tc.saved) {
					t.Errorf("unavailable locale label = %q, want original tag %q marked unavailable", choice.label(), tc.saved)
				}
			}
		})
	}
}

func TestLangPackProblemMessagesCoverEveryKind(t *testing.T) {
	kinds := declaredLangPackKinds(t)
	if len(kinds) != len(langPackProblemMessages) {
		t.Errorf("%d mapped problems for %d Kind constants", len(langPackProblemMessages), len(kinds))
	}
	for kind, name := range kinds {
		message := langPackProblemMessages[kind]
		if message == nil {
			t.Errorf("langpack.%s has no message", name)
			continue
		}
		key := "langPack" + name
		if want, got := locales.Catalog.Format(i18n.Locale(), key, nil), message(); want == key || got != want {
			t.Errorf("langpack.%s maps to %q, want the %s message (%q)", name, got, key, want)
		}
	}
}

// Kind has no exported sentinel. Read the constants so a new value cannot
// pass by simply leaving both the UI mapping and an expected list unchanged.
func declaredLangPackKinds(t *testing.T) map[langpack.Kind]string {
	t.Helper()
	fset := token.NewFileSet()
	packages, err := parser.ParseDir(fset, "../langpack", func(info fs.FileInfo) bool {
		return !strings.HasSuffix(info.Name(), "_test.go")
	}, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, file := range packages["langpack"].Files {
		file.Decls = slices.DeleteFunc(file.Decls, func(decl ast.Decl) bool {
			gen, ok := decl.(*ast.GenDecl)
			return !ok || gen.Tok != token.CONST && gen.Tok != token.TYPE
		})
		files = append(files, file)
	}
	pkg, err := new(types.Config).Check("langpack", fset, files, nil)
	if err != nil {
		t.Fatal(err)
	}
	scope := pkg.Scope()
	kindType := scope.Lookup("Kind").Type()
	kinds := make(map[langpack.Kind]string)
	for _, name := range scope.Names() {
		if c, ok := scope.Lookup(name).(*types.Const); ok && types.Identical(c.Type(), kindType) {
			value, _ := constant.Int64Val(c.Val())
			kinds[langpack.Kind(value)] = name
		}
	}
	return kinds
}
