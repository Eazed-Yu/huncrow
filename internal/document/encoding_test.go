package document

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestEncodingRoundTrip(t *testing.T) {
	tests := []struct {
		encoding Encoding
		fallback Encoding
		raw      string
		text     string
	}{
		{UTF8, "", "café�\r\na\rb\r\n", "café�\na\rb\n"},
		{UTF8BOM, "", "\xef\xbb\xbf星\r\n", "星\n"},
		{UTF16LE, "", "\xff\xfe\x1f\x66\x3d\xd8\x00\xde\x0d\x00\x0a\x00", "星😀\n"},
		{UTF16BE, "", "\xfe\xff\x66\x1f\xd8\x3d\xde\x00\x00\x0d\x00\x0a", "星😀\n"},
		{GBK, GBK, "\xd6\xd0\xce\xc4\r\n", "中文\n"},
		{GB18030, GB18030, "\xd6\xd0\x94\x39\xfc\x36\x84\x31\xa4\x37\r\n", "中😀�\n"},
		{Big5, Big5, "\xc1\x63\xc5\xe9\r\n", "繁體\n"},
		{ShiftJIS, ShiftJIS, "\x93\xfa\x96\x7b\x8c\xea\r\n", "日本語\n"},
		{Latin1, Latin1, "caf\xe9\r\n", "café\n"},
	}
	for _, tt := range tests {
		t.Run(string(tt.encoding), func(t *testing.T) {
			path := writeEncodingFixture(t, tt.raw)
			options := LoadOptions{Fallback: tt.fallback}
			doc, err := Load(path, options)
			if err != nil {
				t.Fatal(err)
			}
			if doc.Kind != Text || doc.Encoding != tt.encoding || doc.EOL != CRLF || doc.Text != tt.text {
				t.Fatalf("Load = kind %v, encoding %q, EOL %q, text %q", doc.Kind, doc.Encoding, doc.EOL, doc.Text)
			}
			assertDecodeMatchesLoad(t, path, tt.raw, options, doc)
			_, err = Save(path, doc.Text, doc.Encoding, doc.EOL, doc.Stamp, SaveOptions{})
			if err != nil {
				t.Fatal(err)
			}
			assertEncodingFixture(t, path, tt.raw)
		})
	}
}

func TestDocumentEncodingSelection(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		options  LoadOptions
		encoding Encoding
		text     string
	}{
		{"valid-utf8-wins-over-fallback", "café", LoadOptions{Fallback: Latin1}, UTF8, "café"},
		{"bom-wins-over-fallback", "\xef\xbb\xbf星", LoadOptions{Fallback: Latin1}, UTF8BOM, "星"},
		{"utf8-with-bom", "\xef\xbb\xbf\xef\xbb\xbf星", LoadOptions{Encoding: UTF8}, UTF8BOM, "\ufeff星"},
		{"explicit-utf8-bom-without-signature", "星", LoadOptions{Encoding: UTF8BOM}, UTF8BOM, "星"},
		{"explicit-legacy-keeps-utf8-bom", "\xef\xbb\xbfA", LoadOptions{Encoding: Latin1}, Latin1, "ï»¿A"},
		{"explicit-utf16le-without-bom", "\x60\x4f\x7d\x59", LoadOptions{Encoding: UTF16LE}, UTF16LE, "你好"},
		{"explicit-utf16be-without-bom", "\x4f\x60\x59\x7d", LoadOptions{Encoding: UTF16BE}, UTF16BE, "你好"},
		{"explicit-utf16-keeps-opposite-bom", "\xfe\xff\x60\x4f\x7d\x59", LoadOptions{Encoding: UTF16LE}, UTF16LE, "\ufffe你好"},
		{"fallback-to-editable-utf8", "A\xff\xfeB", LoadOptions{}, UTF8, "A��B"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := Load(writeEncodingFixture(t, tt.raw), tt.options)
			if err != nil {
				t.Fatal(err)
			}
			if doc.Kind != Text || doc.Encoding != tt.encoding || doc.Text != tt.text || doc.ReadOnly {
				t.Fatalf("Load = kind %v, encoding %q, text %q, read-only %v", doc.Kind, doc.Encoding, doc.Text, doc.ReadOnly)
			}
		})
	}

	path := writeEncodingFixture(t, "\xff")
	for _, o := range []LoadOptions{{Encoding: "other"}, {Fallback: "other"}} {
		if _, err := Load(path, o); !errors.Is(err, ErrUnsupported) {
			t.Errorf("Load with %+v returned %v, want ErrUnsupported", o, err)
		}
		if _, err := Decode("encoding.txt", []byte("\xff"), o); !errors.Is(err, ErrUnsupported) {
			t.Errorf("Decode with %+v returned %v, want ErrUnsupported", o, err)
		}
	}
}

func TestSaveRejectsUnsupportedEncoding(t *testing.T) {
	const original = "original"
	path := writeEncodingFixture(t, original)
	stamp, err := Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		encoding Encoding
		text     string
	}{
		{GBK, "😀"},
		{Big5, "😀"},
		{ShiftJIS, "😀"},
		{Latin1, "😀"},
		{GB18030, "\ue000"},
		{UTF8, "\xff"},
		{"other", "valid text"},
	}
	for _, tt := range tests {
		t.Run(string(tt.encoding), func(t *testing.T) {
			if _, err := Save(path, tt.text, tt.encoding, LF, stamp, SaveOptions{}); !errors.Is(err, ErrUnsupported) {
				t.Fatalf("Save %q returned %v, want ErrUnsupported", tt.text, err)
			}
			assertEncodingFixture(t, path, original)
		})
	}
}

func TestEncodings(t *testing.T) {
	want := []Encoding{"utf-8", "utf-8-bom", "utf-16le", "utf-16be", "gbk", "gb18030", "big5", "shift_jis", "latin1"}
	got := Encodings()
	if !slices.Equal(got, want) {
		t.Fatalf("Encodings = %v, want %v", got, want)
	}
	got[0] = "modified"
	if !slices.Equal(Encodings(), want) {
		t.Fatal("modifying Encodings result changed future calls")
	}
}

func writeEncodingFixture(t *testing.T, raw string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.txt")
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertEncodingFixture(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("saved bytes = %x, want %x", got, want)
	}
}

func TestLossyDecodingProtectsSource(t *testing.T) {
	for _, tt := range []struct {
		name, raw, text string
		options         LoadOptions
	}{
		{"utf8", "a\xffb", "a�b", LoadOptions{}},
		{"utf16le", "\xff\xfea\x00\x00\xd8b\x00", "a�b", LoadOptions{}},
		{"utf16be", "\xfe\xff\x00a\xd8\x00\x00b", "a�b", LoadOptions{}},
		{"gbk", "a\xffb", "a�b", LoadOptions{Fallback: GBK}},
		{"gb18030", "a\x84\x31\xa4\x37\xffb", "a��b", LoadOptions{Fallback: GB18030}},
		{"big5", "a\xffb", "a�b", LoadOptions{Fallback: Big5}},
		{"shiftjis", "a\xffb", "a�b", LoadOptions{Fallback: ShiftJIS}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeEncodingFixture(t, tt.raw)
			doc, err := Load(path, tt.options)
			if err != nil || !doc.Lossy || doc.Text != tt.text {
				t.Fatalf("Load = %+v, %v", doc, err)
			}
			decoded, err := Decode(path, []byte(tt.raw), tt.options)
			if err != nil || !decoded.Lossy || decoded.Text != tt.text {
				t.Fatalf("Decode = %+v, %v", decoded, err)
			}
			for _, force := range []bool{false, true} {
				_, err := Save(path, doc.Text, UTF8, LF, doc.Stamp, SaveOptions{Force: force})
				if !errors.Is(err, ErrLossy) {
					t.Fatalf("Save (Force %t) = %v, want ErrLossy", force, err)
				}
				assertEncodingFixture(t, path, tt.raw)
			}
		})
	}
}

func TestSaveAfterLosslessReopen(t *testing.T) {
	const raw = "caf\xe9"
	path := writeEncodingFixture(t, raw)
	stamp := fixtureStamp(t, path)
	if _, err := Save(path, "café", UTF8, LF, stamp, SaveOptions{}); !errors.Is(err, ErrLossy) {
		t.Fatalf("Save with raw stamp = %v, want ErrLossy", err)
	}
	assertEncodingFixture(t, path, raw)

	doc, err := Load(path, LoadOptions{Encoding: Latin1})
	if err != nil || doc.Lossy || doc.Text != "café" {
		t.Fatalf("Load = %+v, %v", doc, err)
	}
	if _, err := Save(path, doc.Text, UTF8, LF, doc.Stamp, SaveOptions{SourceEncoding: doc.Encoding}); err != nil {
		t.Fatal(err)
	}
	assertEncodingFixture(t, path, "café")
}
