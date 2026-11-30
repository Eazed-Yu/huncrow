package document

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDetectKind(t *testing.T) {
	tests := []struct {
		path string
		raw  string
		kind Kind
	}{
		{"picture.PNG", "\x89PNG\r\n\x1a\n\x00", Image},
		{"picture.jpg", "\xff\xd8\xff\x00", Image},
		{"picture.jpeg", "\xff\xd8\xff\x00", Image},
		{"picture.gif", "GIF87a\x00", Image},
		{"picture.GIF", "GIF89a\x00", Image},
		{"picture.webp", "RIFF\x00\x00\x00\x00WEBP", Image},
		{"picture.SVG", "<svg/>", Image},
		{"picture.ico", "\x00\x00\x01\x00", Image},
		{"picture.bmp", "BM\x00", Image},
		{"picture.png", "plain text", Text},
		{"picture.jpg", "GIF89a\x00", Binary},
		{"picture.webp", "RIFF\x00\x00\x00\x00WAVE", Binary},
		{"picture.dat", "\x89PNG\r\n\x1a\n\x00", Binary},
		{"empty.txt", "", Text},
		{"ascii-utf16-without-bom.txt", "A\x00", Binary},
		{"utf8.txt", "\xef\xbb\xbfA\x00", Binary},
		{"little-endian.txt", "\xff\xfeA\x00", Text},
		{"big-endian.txt", "\xfe\xff\x00A", Text},
		{"nul-at-probe-end.txt", strings.Repeat("a", 8191) + "\x00", Binary},
		{"nul-after-probe.txt", strings.Repeat("a", 8192) + "\x00", Text},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			if got := detectKind(tt.path, []byte(tt.raw)); got != tt.kind {
				t.Errorf("detectKind(%q) = %v, want %v", tt.path, got, tt.kind)
			}
		})
	}
}

func TestNormalizeEOL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		text string
		eol  EOL
	}{
		{"no-line-endings", "alpha\rbeta", "alpha\rbeta", LF},
		{"lf-majority", "a\nb\r\nc\n", "a\nb\nc\n", LF},
		{"crlf-majority", "a\r\nb\r\nc\n", "a\nb\nc\n", CRLF},
		{"tie", "a\nb\r\n", "a\nb\n", LF},
		{"stray-cr", "a\r\r\nb\rc\r\n", "a\r\nb\rc\n", CRLF},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, eol := normalizeEOL(tt.raw)
			if text != tt.text || eol != tt.eol {
				t.Errorf("normalizeEOL = (%q, %q), want (%q, %q)", text, eol, tt.text, tt.eol)
			}
		})
	}
}

func TestDetectIndent(t *testing.T) {
	tests := []struct {
		name string
		text string
		want Indent
	}{
		{"no-indent", "a\nb\n \t \nc\n", Indent{}},
		{"tabs-majority", "a\n b\n\t c\n \td\ne\n", Indent{Tabs: true}},
		{"tabs-tie", "a\n    b\n\tc\n", Indent{Size: 4}},
		{"two-spaces", "a\n  b\n      c\n    d\ne\n  f\n", Indent{Size: 2}},
		{"four-spaces", "a\n    b\n      c\n    d\ne\n    f\n", Indent{Size: 4}},
		{"eight-spaces", "a\n        b\n                c\n        d\n", Indent{Size: 8}},
		{"ignore-blank-lines", "a\n\t \n  b\n     \n    c", Indent{Size: 2}},
		{"choose-smaller-width-on-tie", "a\n    b\n      c\n", Indent{Size: 2}},
		{"no-width-evidence", "  a\n  b\n", Indent{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := detectIndent(tt.text); got != tt.want {
				t.Errorf("detectIndent = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSaveTextCleanup(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		eol     EOL
		options SaveOptions
		raw     string
	}{
		{"trim-trailing-space", " a \t\n\tb\t\n\tc ", LF, SaveOptions{TrimTrailingSpace: true}, " a\n\tb\n\tc"},
		{"add-final-newline", "abc", LF, SaveOptions{FinalNewline: true}, "abc\n"},
		{"empty-text", "", CRLF, SaveOptions{FinalNewline: true}, ""},
		{"one-final-crlf", "first \t\n second\r \t\n\n\n", CRLF, SaveOptions{TrimTrailingSpace: true, FinalNewline: true}, "first\r\n second\r\r\n"},
		{"keep-stray-cr", "a\r\nb\rc\n", CRLF, SaveOptions{}, "a\r\r\nb\rc\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "saved.txt")
			if _, err := Save(path, tt.text, UTF8, tt.eol, Stamp{}, tt.options); err != nil {
				t.Fatal(err)
			}
			assertEncodingFixture(t, path, tt.raw)
		})
	}
}
