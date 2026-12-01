package search

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/fsutil"
)

func readSearchFixture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestReplaceRegexKeepsEncodingAndEOL(t *testing.T) {
	root := searchTempDir(t)
	path := filepath.Join(root, "target.txt")
	if _, err := document.Save(path, " cat-猫 cat-狗\n", document.UTF16LE, document.CRLF, document.Stamp{}, document.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o640); err != nil {
			t.Fatal(err)
		}
	}
	other := writeSearchFixture(t, root, "untouched.txt", "cat-猫")
	q := Query{Pattern: `(cat)-(?P<animal>\pL)`, Regex: true, WholeWord: true, Include: []string{"target.txt"}, MaxResults: 1}
	result, summary := collectSearch(t, root, q)
	if len(result) != 1 || len(result[0].Matches) != 1 || !summary.Truncated {
		t.Fatalf("Run = %+v, %+v", result, summary)
	}
	got, err := Replace(t.Context(), root, q, "$1/${animal}/$$\r\n", []ReplaceTarget{{Path: result[0].Path, Stamp: result[0].Stamp}})
	if err != nil || got.Files != 1 || got.Replacements != 2 || len(got.Skipped) != 0 {
		t.Fatalf("Replace = %+v, %v", got, err)
	}
	doc, err := document.Load(path, document.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Encoding != document.UTF16LE || doc.EOL != document.CRLF || doc.Text != " cat/猫/$\n cat/狗/$\n\n" {
		t.Fatalf("updated document = %+v", doc)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o640 {
			t.Fatalf("replacement permissions = %o, want 640", mode)
		}
	}
	if contents := readSearchFixture(t, other); contents != "cat-猫" {
		t.Fatalf("untargeted file = %q", contents)
	}
}

func TestReplaceLiteralAndZeroWidth(t *testing.T) {
	root := searchTempDir(t)
	path := writeSearchFixture(t, root, "text.txt", "FOO foo\nbar")
	q := Query{Pattern: "foo", WholeWord: true}
	result, _ := collectSearch(t, root, q)
	got, err := Replace(t.Context(), root, q, "$1 $$ ${name}", []ReplaceTarget{{Path: path, Stamp: result[0].Stamp}})
	if err != nil || got.Files != 1 || got.Replacements != 2 || len(got.Skipped) != 0 {
		t.Fatalf("literal Replace = %+v, %v", got, err)
	}
	q = Query{Pattern: `^|$`, Regex: true}
	result, _ = collectSearch(t, root, q)
	got, err = Replace(t.Context(), root, q, "|", []ReplaceTarget{{Path: path, Stamp: result[0].Stamp}})
	if err != nil || got.Replacements != 4 || len(got.Skipped) != 0 {
		t.Fatalf("zero-width Replace = %+v, %v", got, err)
	}
	if contents := readSearchFixture(t, path); contents != "|$1 $$ ${name} $1 $$ ${name}|\n|bar|" {
		t.Fatalf("replaced file = %q", contents)
	}
}

func TestReplaceTextMatchesDisk(t *testing.T) {
	for _, tt := range []struct {
		name             string
		q                Query
		text, repl, want string
		count            int
	}{
		{"literal", Query{Pattern: "f.o"}, "F.O foo f.o\n", "$1", "$1 foo $1\n", 2},
		{"case sensitive", Query{Pattern: "foo", CaseSensitive: true}, "FOO foo\n", "x", "FOO x\n", 1},
		{"whole word", Query{Pattern: "foo", WholeWord: true}, "seafoo foo foo_\n", "x", "seafoo x foo_\n", 1},
		{"captures", Query{Pattern: `(cat)-(?P<name>\pL)`, Regex: true, WholeWord: true}, "cat-猫 cat-狗\n", "$1/${name}", "cat/猫 cat/狗\n", 2},
		{"whole word regex", Query{Pattern: `a+b`, Regex: true, WholeWord: true}, "aaab aab\n", "x", "x x\n", 2},
		{"word boundary alternative", Query{Pattern: `a|ab`, Regex: true, WholeWord: true}, "ab a\n", "x", "x x\n", 2},
		{"unicode words", Query{Pattern: "cat", WholeWord: true}, "猫cat ²cat cat猫 cat² ，cat。\n", "x", "猫cat ²cat cat猫 cat² ，x。\n", 1},
		{"zero width", Query{Pattern: `x*`, Regex: true}, "xxaax", "|", "|a|a|", 3},
		{"multiple lines", Query{Pattern: `^a`, Regex: true}, "a1\na2\n", "b", "b1\nb2\n", 2},
		{"replacement line endings", Query{Pattern: "a"}, "a\n", "b\r\r\n", "b\n\n", 1},
		{"no match", Query{Pattern: "x"}, "a\n", "y", "a\n", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, n, err := ReplaceText(tt.q, tt.repl, tt.text)
			if err != nil || got != tt.want || n != tt.count {
				t.Fatalf("ReplaceText = %q, %d, %v; want %q, %d, nil", got, n, err, tt.want, tt.count)
			}
			root := searchTempDir(t)
			path := writeSearchFixture(t, root, "text.txt", tt.text)
			stamp, err := document.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			summary, err := Replace(t.Context(), root, tt.q, tt.repl, []ReplaceTarget{{Path: path, Stamp: stamp}})
			if err != nil || len(summary.Skipped) != 0 || summary.Replacements != n {
				t.Fatalf("Replace = %+v, %v; want %d replacements and no errors", summary, err, n)
			}
			if disk := readSearchFixture(t, path); disk != got {
				t.Fatalf("disk = %q; ReplaceText = %q", disk, got)
			}
		})
	}
}

func TestReplaceTextQueryOptions(t *testing.T) {
	const original = "foo foo\n"
	got, n, err := ReplaceText(Query{Regex: true}, "bar", original)
	if err != nil || got != original || n != 0 {
		t.Fatalf("ReplaceText with empty pattern = %q, %d, %v", got, n, err)
	}
	got, n, err = ReplaceText(Query{Pattern: "(", Regex: true}, "bar", original)
	if err == nil || got != original || n != 0 {
		t.Fatalf("ReplaceText with invalid regex = %q, %d, %v", got, n, err)
	}

	q := Query{
		Pattern: "foo", Include: []string{"elsewhere.txt"}, Exclude: []string{"*.txt"},
		UseIgnoreFiles: true, MaxResults: -1, MaxFileSize: -1, Git: "missing-git",
		Env: []string{"PATH="}, Overlay: map[string]string{"text.txt": "different"},
	}
	got, n, err = ReplaceText(q, "bar", original)
	if err != nil || got != "bar bar\n" || n != 2 {
		t.Fatalf("ReplaceText with file options = %q, %d, %v", got, n, err)
	}
}

func TestReplaceIgnoresOverlay(t *testing.T) {
	root := searchTempDir(t)
	path := writeSearchFixture(t, root, "text.txt", "foo on disk\n")
	q := Query{Pattern: "foo"}
	results, _ := collectSearch(t, root, q)
	q.Overlay = map[string]string{path: "foo foo in buffer\n"}
	summary, err := Replace(t.Context(), root, q, "bar", []ReplaceTarget{{Path: path, Stamp: results[0].Stamp}})
	if err != nil || summary.Files != 1 || summary.Replacements != 1 || len(summary.Skipped) != 0 {
		t.Fatalf("Replace = %+v, %v", summary, err)
	}
	if disk := readSearchFixture(t, path); disk != "bar on disk\n" {
		t.Fatalf("disk = %q; want disk replacement", disk)
	}
}

func TestReplaceSkipsChangedAndDeletedTargets(t *testing.T) {
	root := searchTempDir(t)
	changed := writeSearchFixture(t, root, "changed.txt", "foo")
	deleted := writeSearchFixture(t, root, "deleted.txt", "foo")
	untouched := writeSearchFixture(t, root, "untouched.txt", "foo")
	mtime := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(changed, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	q := Query{Pattern: "foo"}
	results, _ := collectSearch(t, root, q)
	var targets []ReplaceTarget
	for _, result := range results {
		if result.Path != untouched {
			targets = append(targets, ReplaceTarget{Path: result.Path, Stamp: result.Stamp})
		}
	}
	writeSearchFixture(t, root, "changed.txt", "fOo")
	if err := os.Chtimes(changed, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(deleted); err != nil {
		t.Fatal(err)
	}
	got, err := Replace(t.Context(), root, q, "bar", targets)
	if err != nil || got.Files != 0 || got.Replacements != 0 || len(got.Skipped) != 2 {
		t.Fatalf("Replace = %+v, %v", got, err)
	}
	for _, skipped := range got.Skipped {
		if !errors.Is(skipped.Reason, document.ErrConflict) {
			t.Fatalf("%q skip = %v", skipped.Path, skipped.Reason)
		}
	}
	if contents := readSearchFixture(t, changed); contents != "fOo" {
		t.Fatalf("changed file was overwritten: %q", contents)
	}
	if contents := readSearchFixture(t, untouched); contents != "foo" {
		t.Fatalf("untargeted file was overwritten: %q", contents)
	}
	if _, err := os.Stat(deleted); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted file stat = %v", err)
	}
}

func TestReplaceSkipsUndetectedEncoding(t *testing.T) {
	root := searchTempDir(t)
	original := "foo caf\xe9\n"
	path := writeSearchFixture(t, root, "unknown.txt", original)
	q := Query{Pattern: "foo"}
	results, _ := collectSearch(t, root, q)
	if len(results) != 1 || results[0].Path != path {
		t.Fatalf("Run = %+v", results)
	}
	targets := []ReplaceTarget{{Path: path, Stamp: results[0].Stamp}}
	got, err := Replace(t.Context(), root, q, "bar", targets)
	if err != nil || got.Files != 0 || got.Replacements != 0 || len(got.Skipped) != 1 ||
		!errors.Is(got.Skipped[0].Reason, document.ErrUnsupported) || errors.Is(got.Skipped[0].Reason, document.ErrConflict) {
		t.Fatalf("unsupported encoding Replace = %+v, %v", got, err)
	}
	if contents := readSearchFixture(t, path); contents != original {
		t.Fatalf("original bytes changed to %q", contents)
	}
	changed := "foo caf\xe8\n"
	writeSearchFixture(t, root, "unknown.txt", changed)
	got, err = Replace(t.Context(), root, q, "bar", targets)
	if err != nil || len(got.Skipped) != 1 || !errors.Is(got.Skipped[0].Reason, document.ErrConflict) {
		t.Fatalf("stale target Replace = %+v, %v", got, err)
	}
	if contents := readSearchFixture(t, path); contents != changed {
		t.Fatalf("current bytes changed to %q", contents)
	}
}

func TestReplaceRejectsOutsideTargets(t *testing.T) {
	root := searchTempDir(t)
	outside := writeSearchFixture(t, searchTempDir(t), "real.txt", "foo")
	stamp, err := document.Stat(outside)
	if err != nil {
		t.Fatal(err)
	}
	q := Query{Pattern: "foo"}
	targets := []ReplaceTarget{{Path: outside, Stamp: stamp}}
	got, err := Replace(t.Context(), root, q, "bar", targets)
	if err != nil || len(got.Skipped) != 1 || !errors.Is(got.Skipped[0].Reason, fsutil.ErrOutside) || got.Files != 0 {
		t.Fatalf("outside path Replace = %+v, %v", got, err)
	}
	t.Run("symlink", func(t *testing.T) {
		link := filepath.Join(root, "link.txt")
		if err := os.Symlink(outside, link); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		got, err := Replace(t.Context(), root, q, "bar", []ReplaceTarget{{Path: link, Stamp: stamp}})
		if err != nil || len(got.Skipped) != 1 || !errors.Is(got.Skipped[0].Reason, fsutil.ErrOutside) || got.Files != 0 {
			t.Fatalf("outside symlink Replace = %+v, %v", got, err)
		}
	})
	if contents := readSearchFixture(t, outside); contents != "foo" {
		t.Fatalf("outside file was overwritten: %q", contents)
	}
}

func TestReplaceCanceledBeforeWriting(t *testing.T) {
	root := searchTempDir(t)
	path := writeSearchFixture(t, root, "text.txt", "foo")
	q := Query{Pattern: "foo"}
	result, _ := collectSearch(t, root, q)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, err := Replace(ctx, root, q, "bar", []ReplaceTarget{{Path: path, Stamp: result[0].Stamp}})
	if !errors.Is(err, context.Canceled) || got.Files != 0 || readSearchFixture(t, path) != "foo" {
		t.Fatalf("canceled Replace = %+v, %v", got, err)
	}
}

func TestReplaceSkipsLossyUTF16(t *testing.T) {
	const raw = "\xff\xfef\x00o\x00o\x00\x00\xd8"
	root := searchTempDir(t)
	path := writeSearchFixture(t, root, "lossy.txt", raw)
	stamp, err := document.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	got, err := Replace(t.Context(), root, Query{Pattern: "foo"}, "bar", []ReplaceTarget{{Path: path, Stamp: stamp}})
	if err != nil || got.Files != 0 || len(got.Skipped) != 1 || !errors.Is(got.Skipped[0].Reason, document.ErrLossy) {
		t.Fatalf("Replace = %+v, %v", got, err)
	}
	if disk := readSearchFixture(t, path); disk != raw {
		t.Errorf("disk bytes = %x, want %x", disk, raw)
	}
}

func TestReplaceSkipsReadOnlyFile(t *testing.T) {
	root := searchTempDir(t)
	const original = "foo on disk\n"
	path := writeSearchFixture(t, root, "readonly.txt", original)
	stamp, err := document.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, 0o600); err != nil {
			t.Error(err)
		}
	})
	got, err := Replace(t.Context(), root, Query{Pattern: "foo"}, "bar", []ReplaceTarget{{Path: path, Stamp: stamp}})
	if err != nil || got.Files != 0 || len(got.Skipped) != 1 || !errors.Is(got.Skipped[0].Reason, document.ErrReadOnly) {
		t.Fatalf("Replace = %+v, %v", got, err)
	}
	if disk := readSearchFixture(t, path); disk != original {
		t.Errorf("disk = %q, want %q", disk, original)
	}
}
