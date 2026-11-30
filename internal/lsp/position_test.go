package lsp

import "testing"

func TestLSPPositionRoundTrip(t *testing.T) {
	text := "a中😀e\u0301\r\nz\r尾\n"
	cases := []struct {
		offset, line       int
		utf8, utf16, utf32 int
	}{
		{0, 0, 0, 0, 0},
		{1, 0, 1, 1, 1},
		{4, 0, 4, 2, 2},
		{8, 0, 8, 4, 3},
		{9, 0, 9, 5, 4},
		{11, 0, 11, 6, 5},
		{13, 1, 0, 0, 0},
		{14, 1, 1, 1, 1},
		{15, 2, 0, 0, 0},
		{18, 2, 3, 1, 1},
		{19, 3, 0, 0, 0},
	}
	for _, c := range cases {
		for _, column := range []struct {
			encoding PosEncoding
			units    int
		}{{PositionUTF8, c.utf8}, {PositionUTF16, c.utf16}, {PositionUTF32, c.utf32}} {
			want := Position{Line: c.line, Character: column.units}
			if got := OffsetToPosition(text, c.offset, column.encoding); got != want {
				t.Errorf("%s byte %d: got %+v, want %+v", column.encoding, c.offset, got, want)
			}
			if got := PositionToOffset(text, want, column.encoding); got != c.offset {
				t.Errorf("%s %+v: got byte %d, want %d", column.encoding, want, got, c.offset)
			}
		}
	}
}

func TestLSPPositionClamps(t *testing.T) {
	text := "a中😀\r\nx"
	positions := []struct {
		offset int
		enc    PosEncoding
		want   Position
	}{
		{-5, PositionUTF16, Position{}},
		{99, PositionUTF16, Position{1, 1}},
		{2, PositionUTF8, Position{0, 1}},
		{6, PositionUTF32, Position{0, 2}},
		{9, PositionUTF16, Position{0, 4}},
		{8, "", Position{0, 4}},
	}
	for _, c := range positions {
		if got := OffsetToPosition(text, c.offset, c.enc); got != c.want {
			t.Errorf("%s byte %d: got %+v, want %+v", c.enc, c.offset, got, c.want)
		}
	}
	offsets := []struct {
		position Position
		enc      PosEncoding
		want     int
	}{
		{Position{-1, -1}, PositionUTF16, 0},
		{Position{0, 3}, PositionUTF8, 1},
		{Position{0, 3}, PositionUTF16, 4},
		{Position{0, 100}, PositionUTF32, 8},
		{Position{1, -1}, PositionUTF16, 10},
		{Position{5, 0}, PositionUTF16, len(text)},
	}
	for _, c := range offsets {
		if got := PositionToOffset(text, c.position, c.enc); got != c.want {
			t.Errorf("%s %+v: got byte %d, want %d", c.enc, c.position, got, c.want)
		}
	}
}
