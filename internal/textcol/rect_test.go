package textcol

import (
	"slices"
	"testing"
)

type testLines []string

func (l testLines) LineCount() int    { return len(l) }
func (l testLines) Line(i int) string { return l[i] }

func TestMaxCols(t *testing.T) {
	lines := testLines{"ab", "a\t你", "12345"}
	for _, tt := range []struct {
		name       string
		lines      testLines
		a, b, want int
	}{
		{"forward", lines, 0, 2, 6},
		{"backward", lines, 2, 0, 6},
		{"single line", lines, 2, 2, 5},
		{"clamp both ends", lines, 8, -3, 6},
		{"clamp before first", lines, -8, -1, 2},
		{"clamp after last", lines, 8, 20, 5},
		{"empty text", nil, -1, 3, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := MaxCols(tt.lines, tt.a, tt.b, 4); got != tt.want {
				t.Errorf("MaxCols(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestRect(t *testing.T) {
	ascii := testLines{"abcdef", "123456", "xyzuvw"}
	for _, tt := range []struct {
		name                  string
		lines                 testLines
		anchorLine, anchorCol int
		headLine, headCol     int
		want                  []Span
	}{
		{"down and right", ascii, 0, 1, 2, 4,
			[]Span{{0, 1, 4, 0}, {1, 1, 4, 0}, {2, 1, 4, 0}}},
		{"up and left", ascii, 2, 4, 0, 1,
			[]Span{{2, 4, 1, 0}, {1, 4, 1, 0}, {0, 4, 1, 0}}},
		{"CJK boundaries", testLines{"你好世界", "一二三四", "甲乙丙丁"}, 0, 2, 2, 6,
			[]Span{{0, 3, 9, 0}, {1, 3, 9, 0}, {2, 3, 9, 0}}},
		{"mixed widths", testLines{"abcz", "你a好"}, 0, 2, 1, 4,
			[]Span{{0, 2, 4, 0}, {1, 3, 4, 0}}},
		// The former editor skipped short intermediate lines in nonzero-width
		// blocks. Rect keeps the row and records how far it is from the block.
		{"short intermediate line", testLines{"0123456789", "ab", "ABCDEFGHIJ"}, 0, 3, 2, 6,
			[]Span{{0, 3, 6, 0}, {1, 2, 2, 1}, {2, 3, 6, 0}}},
		{"zero-width carets", testLines{"hello world", "hi", "hello again"}, 0, 5, 2, 5,
			[]Span{{0, 5, 5, 0}, {1, 2, 2, 3}, {2, 5, 5, 0}}},
		{"all short going left", testLines{"你", "", "abc"}, 0, 8, 2, 4,
			[]Span{{0, 3, 3, 2}, {1, 0, 0, 4}, {2, 3, 3, 1}}},
		{"only right edge is past end", testLines{"a", "abcd"}, 0, 1, 1, 3,
			[]Span{{0, 1, 1, 0}, {1, 1, 3, 0}}},
		{"tabs and spaces", testLines{"\tfoo", "    bar"}, 0, 4, 1, 7,
			[]Span{{0, 1, 4, 0}, {1, 4, 7, 0}}},
		{"single line and negative column", ascii, 1, -5, 1, 3,
			[]Span{{1, 0, 3, 0}}},
		{"clamp both line numbers", ascii, 7, 3, -4, 2,
			[]Span{{2, 3, 2, 0}, {1, 3, 2, 0}, {0, 3, 2, 0}}},
		{"empty text", nil, 0, 0, 0, 0, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := Rect(tt.lines, tt.anchorLine, tt.anchorCol, tt.headLine, tt.headCol, 4)
			if !slices.Equal(got, tt.want) || (got == nil) != (tt.want == nil) {
				t.Errorf("Rect = %+v, want %+v", got, tt.want)
			}
		})
	}
}
