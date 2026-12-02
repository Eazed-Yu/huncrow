package minimap

import (
	"math"
	"slices"
	"testing"
)

func TestLineRuns(t *testing.T) {
	for _, tt := range []struct {
		name             string
		line             string
		tabSize, maxCols int
		spans            []Span
		want             []Run
	}{
		{"empty", "", 0, 0, nil, nil},
		{"whitespace only", " \t\u00a0\u3000", 0, 0, nil, nil},
		{"default tab width", "\tfoo", 0, 0, nil, []Run{{4, 7, 0}}},
		{"negative tab width", "\tx", -2, 0, nil, []Run{{4, 5, 0}}},
		{"custom tab width", "\tx\ty", 3, 0, nil, []Run{{3, 4, 0}, {6, 7, 0}}},
		{"space separates runs", "ab c\u3000d", 4, 0, nil, []Run{{0, 2, 0}, {3, 4, 0}, {6, 7, 0}}},
		{"wide runes", "中😀x", 4, 0, nil, []Run{{0, 5, 0}}},
		{"zero width runes", "\u0301e\u0301\u200Dx", 4, 0, nil, []Run{{0, 2, 0}}},
		{"no occupied columns", "\u0301\u200D", 4, 0, nil, nil},
		{"kind changes", "a中😀z", 4, 0, []Span{{1, 1}, {4, 2}, {8, 2}, {9, 1}}, []Run{{0, 1, 1}, {1, 5, 2}, {5, 6, 1}}},
		{"zero width kind change", "e\u0301x", 4, 0, []Span{{1, 1}, {3, 2}, {4, 1}}, []Run{{0, 1, 1}, {1, 2, 1}}},
		{"span beyond the line", "ab", 4, 0, []Span{{0, 1}, {20, 2}, {40, 3}}, []Run{{0, 2, 2}}},
		{"uncovered tail", "a bc", 4, 0, []Span{{3, 1}}, []Run{{0, 1, 1}, {2, 3, 1}, {3, 4, 0}}},
		{"span inside a rune", "中x", 4, 0, []Span{{1, 1}, {4, 2}}, []Run{{0, 2, 1}, {2, 3, 2}}},
		{"partially and entirely clipped", "ab中文 x", 4, 5, nil, []Run{{0, 5, 0}}},
		{"entirely clipped after a tab", "\tx", 4, 4, nil, nil},
		{"unlimited columns", "\t中", 4, -1, nil, []Run{{4, 6, 0}}},
		{"saturate columns", "\t中", math.MaxInt - 1, 0, nil, []Run{{math.MaxInt - 1, math.MaxInt, 0}}},
		{"invalid UTF-8", "\xf0\x9f \xff中", 4, 0, nil, []Run{{0, 2, 0}, {3, 6, 0}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := LineRuns(nil, tt.line, tt.tabSize, tt.spans, tt.maxCols); !slices.Equal(got, tt.want) {
				t.Errorf("LineRuns = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestLineRunsAppendsToDst(t *testing.T) {
	for _, capacity := range []int{1, 2} {
		dst := make([]Run, 1, capacity)
		dst[0] = Run{0, 1, 0}
		want := []Run{{0, 1, 0}, {1, 3, 0}}
		if got := LineRuns(dst, " ab", 4, nil, 0); !slices.Equal(got, want) || dst[0] != want[0] {
			t.Errorf("capacity %d: LineRuns = %+v, dst = %+v, want %+v and unchanged prefix", capacity, got, dst, want)
		}
	}
}
