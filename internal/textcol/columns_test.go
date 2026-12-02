package textcol

import (
	"math"
	"testing"
)

func TestRuneWidth(t *testing.T) {
	tests := []struct {
		r    rune
		want int
	}{
		{'A', 1},
		{'\t', 1},
		{'中', 2},
		{'，', 2},
		{'カ', 2},
		{'한', 2},
		{'ｶ', 1},
		{'·', 1},
		{'😀', 2},
		{'🇦', 2}, // Emoji_Presentation, even though East_Asian_Width is neutral.
		{'\U0001FAE9', 2},
		{'✈', 1}, // Text presentation by default.
		{'❤', 1},
		{'\uFE0F', 0},     // VS16 in ❤️.
		{'\u200D', 0},     // Zero-width joiner.
		{'\u200B', 0},     // Zero-width space.
		{'\u0301', 0},     // Combining acute accent.
		{'\U00016FE4', 0}, // Combining mark with East_Asian_Width=W.
		{'�', 1},
	}
	for _, tt := range tests {
		if got := RuneWidth(tt.r); got != tt.want {
			t.Errorf("RuneWidth(%U) = %d, want %d", tt.r, got, tt.want)
		}
	}
}

func TestColAt(t *testing.T) {
	tests := []struct {
		line         string
		off, tabSize int
		want         int
	}{
		{"a中", -1, 4, 0},
		{"a中", 2, 4, 1},
		{"a中", 3, 4, 1},
		{"a中", 4, 4, 3},
		{"a中", 99, 4, 3},
		{"\tA中\t😀e\u0301", 1, 4, 4},
		{"\tA中\t😀e\u0301", 5, 4, 7},
		{"\tA中\t😀e\u0301", 6, 4, 8},
		{"\tA中\t😀e\u0301", 7, 4, 8},
		{"\tA中\t😀e\u0301", 10, 4, 10},
		{"\tA中\t😀e\u0301", 12, 4, 11},
		{"a\t", 2, 0, 4},
		{"a\t", 2, -2, 4},
		{"a\t", 2, 3, 3},
		{"\xe4\xb8\xff中", 1, 4, 1},
		{"\xe4\xb8\xff中", 3, 4, 3},
		{"\xe4\xb8\xff中", 4, 4, 3},
		{"\t中", 4, math.MaxInt, math.MaxInt},
	}
	for _, tt := range tests {
		if got := ColAt(tt.line, tt.off, tt.tabSize); got != tt.want {
			t.Errorf("ColAt(%q, %d, %d) = %d, want %d", tt.line, tt.off, tt.tabSize, got, tt.want)
		}
	}
}

func TestLineCols(t *testing.T) {
	tests := []struct {
		line    string
		tabSize int
		want    int
	}{
		{"", 4, 0},
		{"\u0301\u200D", 4, 0},
		{"\tA中\t😀e\u0301", 4, 11},
		{"\tA中\t😀e\u0301", 2, 9},
		{"❤️", 4, 1},
		{"👩\u200D💻", 4, 4},
		{"\xe4\xb8\xff中", 4, 5},
		{"\t\t", math.MaxInt/2 + 1, math.MaxInt},
	}
	for _, tt := range tests {
		if got := LineCols(tt.line, tt.tabSize); got != tt.want {
			t.Errorf("LineCols(%q, %d) = %d, want %d", tt.line, tt.tabSize, got, tt.want)
		}
	}
}

func TestByteAt(t *testing.T) {
	tests := []struct {
		line         string
		col, tabSize int
		off, pad     int
	}{
		{"", 0, 4, 0, 0},
		{"", 2, 4, 0, 2},
		{"\tA中\t😀e\u0301", -1, 4, 0, 0},
		{"\tA中\t😀e\u0301", 1, 4, 0, 0},
		{"\tA中\t😀e\u0301", 4, 4, 1, 0},
		{"\tA中\t😀e\u0301", 6, 4, 2, 0},
		{"\tA中\t😀e\u0301", 9, 4, 6, 0},
		{"\tA中\t😀e\u0301", 11, 4, 13, 0},
		{"\tA中\t😀e\u0301", 14, 4, 13, 3},
		{"a\tb", 4, 0, 2, 0},
		{"a\tb", 3, 3, 2, 0},
		{"\u0301a\u0301中", 0, 4, 0, 0},
		{"\u0301a\u0301中", 1, 4, 5, 0},
		{"\u0301a\u0301中", 2, 4, 5, 0},
		{"\u0301", 1, 4, 2, 1},
		{"\xe4\xb8\xff中", 2, 4, 2, 0},
		{"\xe4\xb8\xff中", 4, 4, 3, 0},
		{"\t中", math.MaxInt, math.MaxInt, 1, 0},
		{"\t\u0301中", math.MaxInt, math.MaxInt, 3, 0},
		{"\t\u0301", math.MaxInt, math.MaxInt, 3, 0},
		{"\t\t", math.MaxInt, math.MaxInt/2 + 1, 1, 0},
	}
	for _, tt := range tests {
		off, pad := ByteAt(tt.line, tt.col, tt.tabSize)
		if off != tt.off || pad != tt.pad {
			t.Errorf("ByteAt(%q, %d, %d) = (%d, %d), want (%d, %d)", tt.line, tt.col, tt.tabSize, off, pad, tt.off, tt.pad)
		}
	}
}

func TestColumnsRoundTrip(t *testing.T) {
	for _, line := range []string{"", "\tA中\t😀e\u0301", "\u0301a\u0301中", "👩\u200D💻", "\xe4\xb8\xff中"} {
		for _, tabSize := range []int{-1, 1, 3, 4, 8} {
			check := func(off int) {
				col := ColAt(line, off, tabSize)
				gotOff, pad := ByteAt(line, col, tabSize)
				if got := ColAt(line, gotOff, tabSize); got != col || pad != 0 {
					t.Errorf("%q at byte %d with tab size %d: round trip = (%d, %d), want (%d, 0)", line, off, tabSize, got, pad, col)
				}
			}
			for off := range line {
				check(off)
			}
			check(len(line))
		}
	}
}

func TestStepCols(t *testing.T) {
	tests := []struct {
		line         string
		col, tabSize int
		next, prev   int
	}{
		{"中\tx", -1, 4, 0, 0},
		{"中\tx", 0, 4, 2, 0},
		{"中\tx", 1, 4, 2, 0},
		{"中\tx", 2, 4, 4, 0},
		{"中\tx", 3, 4, 4, 2},
		{"中\tx", 4, 4, 5, 2},
		{"中\tx", 5, 4, 6, 4},
		{"中\tx", 6, 4, 7, 5},
		{"中\tx", 3, 0, 4, 2},
		{"中\tx", 2, 3, 3, 0},
		{"a\u0301中", 1, 4, 3, 0},
		{"a\u0301中", 3, 4, 4, 1},
		{"\u0301", 0, 4, 1, 0},
		{"", 2, 4, 3, 1},
		{"\xf0\x9f", 1, 4, 2, 0},
		{"", math.MaxInt, 4, math.MaxInt, math.MaxInt - 1},
		{"\t中", math.MaxInt, math.MaxInt, math.MaxInt, 0},
		{"\t\t", math.MaxInt - 1, math.MaxInt/2 + 1, math.MaxInt, math.MaxInt/2 + 1},
	}
	for _, tt := range tests {
		if got := NextCol(tt.line, tt.col, tt.tabSize); got != tt.next {
			t.Errorf("NextCol(%q, %d, %d) = %d, want %d", tt.line, tt.col, tt.tabSize, got, tt.next)
		}
		if got := PrevCol(tt.line, tt.col, tt.tabSize); got != tt.prev {
			t.Errorf("PrevCol(%q, %d, %d) = %d, want %d", tt.line, tt.col, tt.tabSize, got, tt.prev)
		}
	}
}
