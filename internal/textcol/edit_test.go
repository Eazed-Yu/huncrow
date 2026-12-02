package textcol

import (
	"slices"
	"strings"
	"testing"
)

func TestReplaceSpans(t *testing.T) {
	for _, tt := range []struct {
		name   string
		lines  []string
		spans  []Span
		texts  []string
		edits  []Edit
		want   []string
		carets []Caret
	}{
		{
			name:   "broadcast across reversed spans with virtual space",
			lines:  []string{"abcdef", "abc", "uvwxyz"},
			spans:  []Span{{2, 4, 2, 0}, {1, 3, 3, 2}, {0, 1, 3, 0}},
			texts:  []string{"好"},
			edits:  []Edit{{0, 1, 3, "好"}, {1, 3, 3, "  好"}, {2, 2, 4, "好"}},
			want:   []string{"a好def", "abc  好", "uv好yz"},
			carets: []Caret{{2, 5}, {1, 8}, {0, 4}},
		},
		{
			name:   "same-line carets include earlier byte changes",
			lines:  []string{"abcdefgh", "xy"},
			spans:  []Span{{0, 5, 4, 0}, {0, 0, 2, 0}, {1, 1, 1, 0}, {0, 3, 3, 0}},
			texts:  []string{"", "中", "!", "++"},
			edits:  []Edit{{0, 0, 2, "中"}, {0, 3, 3, "++"}, {0, 4, 5, ""}, {1, 1, 1, "!"}},
			want:   []string{"中c++dfgh", "x!y"},
			carets: []Caret{{0, 7}, {0, 3}, {1, 2}, {0, 6}},
		},
		{
			name:   "stable insertions at both edges of a replacement",
			lines:  []string{"abc"},
			spans:  []Span{{0, 1, 2, 0}, {0, 1, 1, 0}, {0, 1, 1, 0}, {0, 2, 2, 0}},
			texts:  []string{"B", "X", "Y", "Z"},
			edits:  []Edit{{0, 1, 1, "X"}, {0, 1, 1, "Y"}, {0, 1, 2, "B"}, {0, 2, 2, "Z"}},
			want:   []string{"aXYBZc"},
			carets: []Caret{{0, 4}, {0, 2}, {0, 3}, {0, 5}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			edits, carets, ok := ReplaceSpans(tt.spans, tt.texts)
			if !ok || !slices.Equal(edits, tt.edits) || !slices.Equal(carets, tt.carets) {
				t.Fatalf("ReplaceSpans = %+v, %+v, %v; want %+v, %+v, true", edits, carets, ok, tt.edits, tt.carets)
			}
			if got := applyEdits(tt.lines, edits); !slices.Equal(got, tt.want) {
				t.Errorf("edited lines = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReplaceSpansRejectsInvalidInput(t *testing.T) {
	span := []Span{{0, 0, 1, 0}}
	for _, tt := range []struct {
		name  string
		spans []Span
		texts []string
	}{
		{"no spans", nil, []string{"x"}},
		{"no texts", span, nil},
		{"too many texts", span, []string{"x", "y"}},
		{"line feed", span, []string{"a\nb"}},
		{"carriage return", []Span{{0, 0, 1, 0}, {1, 1, 1, 0}}, []string{"ok", "a\rb"}},
		{"overlapping replacements", []Span{{0, 3, 1, 0}, {0, 2, 4, 0}}, []string{"x"}},
		{"insertion inside replacement", []Span{{0, 1, 4, 0}, {0, 2, 2, 0}}, []string{"x"}},
		{"negative line", []Span{{-1, 0, 1, 0}}, []string{"x"}},
		{"negative offset", []Span{{0, -1, 1, 0}}, []string{"x"}},
		{"negative padding", []Span{{0, 1, 1, -1}}, []string{"x"}},
		{"padding on a selection", []Span{{0, 1, 2, 1}}, []string{"x"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if edits, carets, ok := ReplaceSpans(tt.spans, tt.texts); ok || edits != nil || carets != nil {
				t.Errorf("ReplaceSpans = %+v, %+v, %v; want nil, nil, false", edits, carets, ok)
			}
		})
	}
}

func TestSplitLines(t *testing.T) {
	for _, tt := range []struct {
		text string
		want []string
	}{
		{"", nil},
		{"one", []string{"one"}},
		{"a\r\nb\rc\n", []string{"a", "b", "c"}},
		{"a\r\n\r\n", []string{"a", ""}},
		{"\r", []string{""}},
		{"\na\rb", []string{"", "a", "b"}},
	} {
		if got := SplitLines(tt.text); !slices.Equal(got, tt.want) || (got == nil) != (tt.want == nil) {
			t.Errorf("SplitLines(%q) = %q, want %q", tt.text, got, tt.want)
		}
	}
}

func TestDistribute(t *testing.T) {
	for _, tt := range []struct {
		text string
		n    int
		want []string
	}{
		{"a\r\nb\r", 2, []string{"a", "b"}},
		{"a\n\n", 2, []string{"a", ""}},
		{"a\nb", 3, nil},
		{"a", 1, nil},
		{"", 2, nil},
		{"", 0, nil},
	} {
		if got, ok := Distribute(tt.text, tt.n); ok != (tt.want != nil) || !slices.Equal(got, tt.want) {
			t.Errorf("Distribute(%q, %d) = %q, %v; want %q, %v", tt.text, tt.n, got, ok, tt.want, tt.want != nil)
		}
	}
}

func TestPasteBlock(t *testing.T) {
	for _, tt := range []struct {
		name      string
		lines     testLines
		line, col int
		block     []string
		edits     []Edit
		want      []string
		caret     Caret
	}{
		{"within existing lines", testLines{"alpha", "beta"}, 0, 2, []string{"X", "世界"},
			[]Edit{{0, 2, 2, "X"}, {1, 2, 2, "世界"}}, []string{"alXpha", "be世界ta"}, Caret{1, 8}},
		{"pad short and empty lines", testLines{"header", "abc", "", "123456", "tail"}, 1, 4, []string{"X", "中", "Z"},
			[]Edit{{1, 3, 3, " X"}, {2, 0, 0, "    中"}, {3, 4, 4, "Z"}},
			[]string{"header", "abc X", "    中", "1234Z56", "tail"}, Caret{3, 5}},
		{"append missing lines", testLines{"first", "abcde"}, 1, 2, []string{"X", "Y", "中"},
			[]Edit{{1, 2, 2, "X"}, {1, 5, 5, "\n  Y\n  中"}}, []string{"first", "abXcde", "  Y", "  中"}, Caret{3, 5}},
		{"append when the last line is short", testLines{"a"}, 0, 3, []string{"X", "Y"},
			[]Edit{{0, 1, 1, "  X"}, {0, 1, 1, "\n   Y"}}, []string{"a  X", "   Y"}, Caret{1, 4}},
		{"append when the last line is empty", testLines{"first", ""}, 1, 0, []string{"X", "Y", ""},
			[]Edit{{1, 0, 0, "X"}, {1, 0, 0, "\nY\n"}}, []string{"first", "X", "Y", ""}, Caret{3, 0}},
		{"zero-line text", nil, 0, 2, []string{"X", "Y"},
			[]Edit{{0, 0, 0, "  X\n  Y"}}, []string{"  X", "  Y"}, Caret{1, 3}},
		{"snap inside a wide character and a tab", testLines{"a中文", "\tfoo"}, 0, 2, []string{"X", "Y"},
			[]Edit{{0, 1, 1, "X"}, {1, 0, 0, "Y"}}, []string{"aX中文", "Y\tfoo"}, Caret{1, 1}},
		{"negative column", testLines{"x"}, 0, -3, []string{"A", "B"},
			[]Edit{{0, 0, 0, "A"}, {0, 1, 1, "\nB"}}, []string{"Ax", "B"}, Caret{1, 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			edits, caret, ok := PasteBlock(tt.lines, tt.line, tt.col, 4, tt.block)
			if !ok || !slices.Equal(edits, tt.edits) || caret != tt.caret {
				t.Fatalf("PasteBlock = %+v, %+v, %v; want %+v, %+v, true", edits, caret, ok, tt.edits, tt.caret)
			}
			if got := applyEdits(tt.lines, edits); !slices.Equal(got, tt.want) {
				t.Errorf("edited lines = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPasteBlockRejectsInvalidInput(t *testing.T) {
	lines := testLines{"abc"}
	for _, tt := range []struct {
		name  string
		lines testLines
		line  int
		block []string
	}{
		{"empty block", lines, 0, nil},
		{"negative start", lines, -1, []string{"X"}},
		{"nonexistent start", lines, 1, []string{"X"}},
		{"nonexistent start in empty text", nil, 1, []string{"X"}},
		{"carriage return", lines, 0, []string{"X\rY"}},
		{"line feed in appended item", lines, 0, []string{"X", "Y\nZ"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if edits, caret, ok := PasteBlock(tt.lines, tt.line, 4, 4, tt.block); ok || edits != nil || caret != (Caret{}) {
				t.Errorf("PasteBlock = %+v, %+v, %v; want nil, zero caret, false", edits, caret, ok)
			}
		})
	}
}

func applyEdits(lines []string, edits []Edit) []string {
	result := slices.Clone(lines)
	if len(result) == 0 {
		result = []string{""}
	}
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		line := result[e.Line]
		updated := strings.Split(line[:e.Start]+e.Text+line[e.End:], "\n")
		result = slices.Replace(result, e.Line, e.Line+1, updated...)
	}
	return result
}
