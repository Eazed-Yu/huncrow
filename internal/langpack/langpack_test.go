package langpack

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/egoist/mygo/i18n"
)

func TestLoadAddsToMyGoCatalog(t *testing.T) {
	src := sourceFS(`{"hello":"Hello, {first} {last}!","fallback":"English","@hello":{"description":"ignored"}}`)
	dir := t.TempDir()
	const french = "{\n  \"@@locale\": \"FR\", \"hello\": \"Bonjour, {first} !\",\n" +
		`  "@hello":{"style":"{"}, "@@ignored":[0], "mygo.cancel":"Annuler"` + "\n}\n"
	writeCatalog(t, filepath.Join(dir, "fr.json"), french)
	writeCatalog(t, filepath.Join(dir, "EN.json"), "invalid JSON")
	result, err := Load(dir, src, "en", []string{"en", "zh-Hans", "zh-Hant"})
	if err != nil {
		t.Fatal(err)
	}
	assertProblems(t, result.Problems, []Problem{{File: "EN.json", Kind: BuiltinTag, Detail: "EN"}})
	if len(result.Packs) != 1 {
		t.Fatalf("got %d packs, want 1", len(result.Packs))
	}
	pack := result.Packs[0]
	if pack.Tag != "fr" || pack.File != "fr.json" || pack.Missing != 1 || string(pack.Data) != french {
		t.Fatalf("pack = %+v with data %q", pack, pack.Data)
	}
	files := result.FS()
	if err := fstest.TestFS(files, "fr.json"); err != nil {
		t.Fatal(err)
	}
	if data, err := fs.ReadFile(files, "fr.json"); err != nil || string(data) != french {
		t.Fatalf("fr.json = %q, %v", data, err)
	}
	if _, err := fs.Stat(files, "EN.json"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("rejected file in FS: %v", err)
	}
	catalog, err := i18n.NewCatalog(src, "en")
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.Add(files); err != nil {
		t.Fatal(err)
	}
	if got := catalog.Format("fr", "hello", map[string]any{"first": "Ada", "last": "Lovelace"}); got != "Bonjour, Ada !" {
		t.Errorf("French formatting = %q", got)
	}
	if got := catalog.Format("fr", "fallback", nil); got != "English" {
		t.Errorf("source fallback = %q", got)
	}
}

func TestLoadEmptyOrMissingDir(t *testing.T) {
	for _, dir := range []string{"", filepath.Join(t.TempDir(), "missing"), t.TempDir()} {
		result, err := Load(dir, sourceFS(`{}`), "en", nil)
		if err != nil || result.Packs != nil || result.Problems != nil {
			t.Errorf("Load(%q) = %+v, %v", dir, result, err)
		}
	}
}

func TestLoadMissingDirDoesNotReadSource(t *testing.T) {
	for _, dir := range []string{"", filepath.Join(t.TempDir(), "missing")} {
		if _, err := Load(dir, nil, "en", nil); err != nil {
			t.Errorf("Load(%q) = %v", dir, err)
		}
	}
}

func TestLoadFilenameRules(t *testing.T) {
	dir := t.TempDir()
	for _, file := range []string{
		"fr.json", "pt-BR.json", "pt.json", "zh-Hant-HK.json", "DE.json",
		"français.json", "fr_FR.json", ".json", "-fr.json",
		"eN.json", "ZH-HANS.json", "zh-hant.json",
		"no.JSON", "es.json.bak", "readme.txt",
	} {
		writeCatalog(t, filepath.Join(dir, file), `{}`)
	}
	nested := filepath.Join(dir, "nl.json")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	writeCatalog(t, filepath.Join(nested, "nl.json"), `{}`)
	result, err := Load(dir, sourceFS(`{}`), "en", []string{"en", "zh-Hans", "zh-Hant"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"fr", "pt", "pt-BR", "zh-Hant-HK"}
	if got := result.Tags(); !slices.Equal(got, want) {
		t.Errorf("Tags() = %v, want %v", got, want)
	}
	var tags []string
	for _, pack := range result.Packs {
		tags = append(tags, pack.Tag)
	}
	if !slices.Equal(tags, want) {
		t.Errorf("pack order = %v, want %v", tags, want)
	}
	if _, err := fs.ReadFile(result.FS(), "pt-BR.json"); err != nil {
		t.Errorf("FS does not keep the file name: %v", err)
	}
	assertProblems(t, result.Problems, []Problem{
		{File: "-fr.json", Kind: InvalidTag, Detail: "-fr"},
		{File: ".json", Kind: InvalidTag},
		{File: "DE.json", Kind: InvalidTag, Detail: "DE: rename to de.json"},
		{File: "ZH-HANS.json", Kind: BuiltinTag, Detail: "ZH-HANS"},
		{File: "eN.json", Kind: BuiltinTag, Detail: "eN"},
		{File: "fr_FR.json", Kind: InvalidTag, Detail: "fr_FR"},
		{File: "français.json", Kind: InvalidTag, Detail: "français"},
		{File: "zh-hant.json", Kind: BuiltinTag, Detail: "zh-hant"},
	})
}

func TestFilterCandidatesCaseCollisions(t *testing.T) {
	french := []candidate{{file: "FR.json", tag: "FR"}, {file: "fr.json", tag: "fr"}}
	accepted := candidate{file: "de.json", tag: "de"}
	for _, kind := range []Kind{DuplicateTag, BuiltinTag} {
		var builtin []string
		if kind == BuiltinTag {
			builtin = []string{"Fr"}
		}
		files, problems := filterCandidates(append(slices.Clone(french), accepted), builtin)
		if !slices.Equal(files, []candidate{accepted}) {
			t.Errorf("builtin %v: accepted = %v", builtin, files)
		}
		assertProblems(t, problems, []Problem{
			{File: "FR.json", Kind: kind, Detail: "FR"},
			{File: "fr.json", Kind: kind, Detail: "fr"},
		})
	}
}

func TestFilterCandidatesInvalidTagDoesNotCollide(t *testing.T) {
	korean := candidate{file: "ko.json", tag: "ko"}
	invalid := candidate{file: "Ko.json", tag: "Ko"}
	files, problems := filterCandidates([]candidate{korean, invalid}, nil)
	if !slices.Equal(files, []candidate{korean}) {
		t.Errorf("accepted = %v, want %v", files, korean)
	}
	assertProblems(t, problems, []Problem{{File: invalid.file, Kind: InvalidTag, Detail: invalid.tag}})
}

func TestLoadDuplicateTagsBeforeReading(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, filepath.Join(dir, "fr.json"), `{"message":"French"}`)
	upper := filepath.Join(dir, "FR.json")
	file, err := os.OpenFile(upper, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		t.Skip("temporary directory is on a case-insensitive filesystem")
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	writeCatalog(t, upper, `invalid JSON`)
	result, err := Load(dir, sourceFS(`{"message":"English"}`), "en", nil)
	if err != nil || len(result.Packs) != 0 {
		t.Fatalf("Load = %+v, %v", result, err)
	}
	assertProblems(t, result.Problems, []Problem{
		{File: "FR.json", Kind: DuplicateTag, Detail: "FR"},
		{File: "fr.json", Kind: DuplicateTag, Detail: "fr"},
	})
}

func TestLoadDirectoryReadError(t *testing.T) {
	notDir := filepath.Join(t.TempDir(), "not-a-directory")
	writeCatalog(t, notDir, "")
	_, wantErr := os.ReadDir(notDir)
	result, err := Load(notDir, sourceFS(`{}`), "en", nil)
	if err != nil || len(result.Packs) != 0 {
		t.Fatalf("Load = %+v, %v", result, err)
	}
	// File is "." because the diagnostic concerns the scan, not a catalog.
	assertProblems(t, result.Problems, []Problem{{File: ".", Kind: ReadFailed, Detail: wantErr.Error()}})
}

func TestLoadSymlinks(t *testing.T) {
	for _, target := range []string{"file", "directory", "missing"} {
		t.Run(target, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, target)
			switch target {
			case "file":
				writeCatalog(t, path, `{}`)
			case "directory":
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			link := filepath.Join(dir, "fr.json")
			if err := os.Symlink(path, link); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("could not create symlink on Windows: %v", err)
				}
				t.Fatal(err)
			}
			result, err := Load(dir, sourceFS(`{}`), "en", nil)
			if err != nil {
				t.Fatal(err)
			}
			var tags []string
			var problems []Problem
			switch target {
			case "file":
				tags = []string{"fr"}
			case "missing":
				_, err := os.Stat(link)
				problems = []Problem{{File: "fr.json", Kind: ReadFailed, Detail: err.Error()}}
			}
			if got := result.Tags(); !slices.Equal(got, tags) {
				t.Errorf("accepted symlinks = %v, want %v", got, tags)
			}
			assertProblems(t, result.Problems, problems)
		})
	}
}

func TestLoadFileSizeLimit(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, filepath.Join(dir, "fr.json"), "{}"+strings.Repeat(" ", MaxFileSize-2))
	oversized := filepath.Join(dir, "es.json")
	writeCatalog(t, oversized, "")
	if err := os.Truncate(oversized, MaxFileSize+1); err != nil {
		t.Fatal(err)
	}
	result, err := Load(dir, sourceFS(`{}`), "en", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Packs) != 1 || result.Packs[0].Tag != "fr" || len(result.Packs[0].Data) != MaxFileSize {
		t.Errorf("expected only fr at exactly %d bytes, got tags %v", MaxFileSize, result.Tags())
	}
	assertProblems(t, result.Problems, []Problem{{File: "es.json", Kind: TooLarge, Detail: errTooLarge.Error()}})
}

func TestResultTagsDoesNotMutatePacks(t *testing.T) {
	result := Result{Packs: []Pack{{Tag: "fr"}, {Tag: "de"}}}
	tags := result.Tags()
	if !slices.Equal(tags, []string{"de", "fr"}) {
		t.Errorf("Tags() = %v", tags)
	}
	tags[0] = "es"
	if result.Packs[0].Tag != "fr" || result.Packs[1].Tag != "de" {
		t.Errorf("Tags() modified packs: %+v", result.Packs)
	}
}

func sourceFS(data string) fstest.MapFS {
	return fstest.MapFS{"en.json": {Data: []byte(data)}}
}

func writeCatalog(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertProblems(t *testing.T, got, want []Problem) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("Problems = %+v\nwant     = %+v", got, want)
	}
}

func TestFilterCandidatesNonCanonicalTag(t *testing.T) {
	files := []candidate{{file: "PT-br.json", tag: "PT-br"}, {file: "fr.json", tag: "fr"}}
	accepted, problems := filterCandidates(files, []string{"en"})
	if len(accepted) != 1 || accepted[0].tag != "fr" {
		t.Fatalf("accepted = %v, want only fr", accepted)
	}
	assertProblems(t, problems, []Problem{{File: "PT-br.json", Kind: InvalidTag, Detail: "PT-br: rename to pt-BR.json"}})
}

func TestEnsureDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "locales")
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("Stat = %v, %v", info, err)
	}
	if err := EnsureDir(dir); err != nil {
		t.Fatalf("second EnsureDir = %v", err)
	}
	if err := EnsureDir(""); err == nil {
		t.Fatal(`EnsureDir("") = nil`)
	}
}
