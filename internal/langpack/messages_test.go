package langpack

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/egoist/mygo/i18n"
)

func TestLoadSourceErrors(t *testing.T) {
	for _, tc := range []struct {
		name, data, want string
	}{
		{"malformed JSON", `{`, "unexpected end of JSON input"},
		{"not an object", `[]`, "cannot unmarshal array"},
		{"null object", `null`, "expected a JSON object"},
		{"not a string", `{"hello":4}`, `key "hello": json: cannot unmarshal number`},
		{"null message", `{"hello":null}`, `key "hello": expected a JSON string`},
		{"invalid ICU", `{"hello":"{name"}`, `key "hello": i18n: unclosed argument`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeCatalog(t, filepath.Join(dir, "fr.json"), `{}`)
			result, err := Load(dir, sourceFS(tc.data), "en", nil)
			if err == nil || !strings.Contains(err.Error(), "parse source en.json") || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want source error containing %q", err, tc.want)
			}
			if len(result.Packs) != 0 || len(result.Problems) != 0 {
				t.Errorf("fatal source error returned a nonempty result: %+v", result)
			}
		})
	}
	_, err := Load(t.TempDir(), fstest.MapFS{}, "de", nil)
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "de.json") {
		t.Errorf("missing source error = %v", err)
	}
}

func TestLoadUsesNamedSource(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, filepath.Join(dir, "fr.json"), `{"hello":"Bonjour"}`)
	result, err := Load(dir, fstest.MapFS{
		"en.json": {Data: []byte(`{"other":"English"}`)},
		"de.json": {Data: []byte(`{"hello":"Hallo"}`)},
	}, "de", nil)
	if err != nil || len(result.Packs) != 1 || len(result.Problems) != 0 || result.Packs[0].Missing != 0 {
		t.Errorf("Load with de source = %+v, %v", result, err)
	}
}

func TestLoadRejectsInvalidJSONAndLocale(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		kind       Kind
		detail     string
	}{
		{"syntax", `{"hello":`, InvalidJSON, "unexpected end of JSON input"},
		{"array", `[]`, InvalidJSON, "cannot unmarshal array"},
		{"scalar", `4`, InvalidJSON, "cannot unmarshal number"},
		{"null", `null`, InvalidJSON, "expected a JSON object"},
		{"locale array", `{"@@locale":[]}`, InvalidJSON, "cannot unmarshal array"},
		{"null locale", `{"@@locale":null}`, InvalidJSON, "expected a JSON string"},
		{"wrong locale", `{"@@locale":"de"}`, TagMismatch, "de"},
		{"Unicode case fold", `{"@@locale":"Ko"}`, TagMismatch, "Ko"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeCatalog(t, filepath.Join(dir, "ko.json"), tc.data)
			result, err := Load(dir, sourceFS(`{}`), "en", nil)
			if err != nil || len(result.Packs) != 0 || len(result.Problems) != 1 {
				t.Fatalf("Load = %+v, %v", result, err)
			}
			problem := result.Problems[0]
			if problem.File != "ko.json" || problem.Key != "" || problem.Kind != tc.kind || !strings.Contains(problem.Detail, tc.detail) {
				t.Errorf("problem = %+v, want kind %d with detail %q", problem, tc.kind, tc.detail)
			}
		})
	}
}

func TestLoadCollectsAllMessageProblems(t *testing.T) {
	dir := t.TempDir()
	const english = `{
		"bad":"English", "date":"{when, date}", "nullable":"English",
		"numberValue":"English", "objectValue":"English", "ordinary":"{name}",
		"plural":"{n, plural, other {#}}", "typed":"English", "mygo.optional":"{name, number}"
	}`
	writeCatalog(t, filepath.Join(dir, "fr.json"), `{
		"@@locale":"de", "bad":"{", "date":"{when, time}", "mygo.optional":"{",
		"nullable":null, "numberValue":2, "objectValue":{}, "ordinary":"{name, number} {zzExtra} {aaExtra}",
		"plural":"{n, plural, one {#}}", "typed":false, "unknown":"{", "@unknown":{"metadata":"{"}
	}`)
	writeCatalog(t, filepath.Join(dir, "es.json"), `{"bad":"Español","mygo.optional":"{anything, date}"}`)
	result, err := Load(dir, sourceFS(english), "en", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.Tags(), []string{"es"}) || result.Packs[0].Missing != 7 {
		t.Errorf("accepted packs = %+v", result.Packs)
	}
	_, icuErr := i18n.ParseMessage("{")
	_, pluralErr := i18n.ParseMessage("{n, plural, one {#}}")
	var value string
	boolErr := json.Unmarshal([]byte("false"), &value)
	numberErr := json.Unmarshal([]byte("2"), &value)
	objectErr := json.Unmarshal([]byte("{}"), &value)
	assertProblems(t, result.Problems, []Problem{
		{File: "fr.json", Kind: TagMismatch, Detail: "de"},
		{File: "fr.json", Key: "bad", Kind: InvalidMessage, Detail: icuErr.Error()},
		{File: "fr.json", Key: "date", Kind: ArgMismatch, Detail: "when"},
		{File: "fr.json", Key: "mygo.optional", Kind: InvalidMessage, Detail: icuErr.Error()},
		{File: "fr.json", Key: "nullable", Kind: InvalidJSON, Detail: "expected a JSON string, got null"},
		{File: "fr.json", Key: "numberValue", Kind: InvalidJSON, Detail: numberErr.Error()},
		{File: "fr.json", Key: "objectValue", Kind: InvalidJSON, Detail: objectErr.Error()},
		{File: "fr.json", Key: "ordinary", Kind: ArgMismatch, Detail: "name"},
		{File: "fr.json", Key: "ordinary", Kind: ArgMismatch, Detail: "zzExtra"},
		{File: "fr.json", Key: "ordinary", Kind: ArgMismatch, Detail: "aaExtra"},
		{File: "fr.json", Key: "plural", Kind: InvalidMessage, Detail: pluralErr.Error()},
		{File: "fr.json", Key: "typed", Kind: InvalidJSON, Detail: boolErr.Error()},
		{File: "fr.json", Key: "unknown", Kind: UnknownKey},
		{File: "fr.json", Key: "unknown", Kind: InvalidMessage, Detail: icuErr.Error()},
	})
}

func TestLoadArgumentKindCompatibility(t *testing.T) {
	cases := []struct {
		kind, message string
		compatible    []string
	}{
		{"plain", "{arg}", []string{"plain"}},
		{"number", "{arg, number}", []string{"plain", "number", "plural", "selectordinal"}},
		{"plural", "{arg, plural, other {#}}", []string{"plain", "number", "plural", "selectordinal"}},
		{"selectordinal", "{arg, selectordinal, other {#}}", []string{"plain", "number", "plural", "selectordinal"}},
		{"select", "{arg, select, other {Other}}", []string{"plain", "select"}},
		{"date", "{arg, date}", []string{"plain", "date"}},
		{"time", "{arg, time}", []string{"plain", "time"}},
	}
	for _, source := range cases {
		for _, translation := range cases {
			t.Run(source.kind+"/"+translation.kind, func(t *testing.T) {
				dir := t.TempDir()
				writeCatalog(t, filepath.Join(dir, "fr.json"), `{"message":"`+translation.message+`"}`)
				result, err := Load(dir, sourceFS(`{"message":"`+source.message+`"}`), "en", nil)
				if err != nil {
					t.Fatal(err)
				}
				if slices.Contains(source.compatible, translation.kind) {
					if len(result.Packs) != 1 || len(result.Problems) != 0 {
						t.Errorf("compatible translation rejected: %+v", result)
					}
					return
				}
				if len(result.Packs) != 0 {
					t.Errorf("incompatible translation accepted: %+v", result.Packs)
				}
				assertProblems(t, result.Problems, []Problem{{File: "fr.json", Key: "message", Kind: ArgMismatch, Detail: "arg"}})
			})
		}
	}
}

func TestLoadChecksNestedArguments(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, filepath.Join(dir, "fr.json"), `{"message":"{n, plural, other {{extra}}}"}`)
	result, err := Load(dir, sourceFS(`{"message":"{n, plural, other {{existing}}}"}`), "en", nil)
	if err != nil || len(result.Packs) != 0 {
		t.Fatalf("Load = %+v, %v", result, err)
	}
	assertProblems(t, result.Problems, []Problem{{File: "fr.json", Key: "message", Kind: ArgMismatch, Detail: "extra"}})
}

func TestBuiltinCatalogsValid(t *testing.T) {
	src := os.DirFS(filepath.Join("..", "..", "locales"))
	dir := t.TempDir()
	files := []string{"zh-Hans.json", "zh-Hant.json"}
	for _, name := range files {
		data, err := fs.ReadFile(src, name)
		if err != nil {
			t.Fatal(err)
		}
		writeCatalog(t, filepath.Join(dir, name), string(data))
	}
	result, err := Load(dir, src, "en", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range result.Problems {
		data, err := fs.ReadFile(src, p.File)
		if err != nil {
			t.Errorf("%s key %q kind %d: %s (cannot show its text: %v)", p.File, p.Key, p.Kind, p.Detail, err)
			continue
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err == nil && p.Key != "" {
			data = raw[p.Key]
		}
		t.Errorf("%s key %q kind %d: %s\n  text: %s", p.File, p.Key, p.Kind, p.Detail, data)
	}
	if len(result.Packs) != len(files) {
		t.Errorf("accepted %v, want both built-in translations", result.Tags())
	}
}
