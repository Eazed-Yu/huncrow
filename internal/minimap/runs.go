// Package minimap computes text blocks and coordinates for the minimap beside
// an editor or a diff. All functions are pure and safe for concurrent use.
// Coordinates are in DIPs unless stated otherwise.
package minimap

import (
	"math"
	"unicode"

	"github.com/Licoy/huncrow/internal/textcol"
)

// Span is one token of a line. It runs from the previous span's end (or the
// start of the line) to End, an exclusive byte offset, and has a caller-defined
// Kind. End is clamped to the line length and uncovered bytes have Kind 0.
type Span struct {
	End  int
	Kind uint8
}

// Run is a stretch of non-blank text of one Kind, from display column Start
// (inclusive) to End (exclusive).
type Run struct {
	Start, End int
	Kind       uint8
}

// LineRuns appends a line's non-blank runs to dst. Whitespace separates runs,
// as do changes in span Kind. A rune takes the Kind of its first byte. Tabs
// advance to the next multiple of tabSize (4 when tabSize <= 0), other widths
// follow textcol.RuneWidth, and each invalid UTF-8 byte takes one column.
// Runs are clipped at maxCols, or at the largest int when maxCols <= 0.
func LineRuns(dst []Run, line string, tabSize int, spans []Span, maxCols int) []Run {
	if tabSize <= 0 {
		tabSize = 4
	}
	if maxCols <= 0 {
		maxCols = math.MaxInt
	}

	col, active := 0, -1
	for offset, r := range line {
		if col == maxCols {
			break
		}
		for len(spans) > 0 && spans[0].End <= offset {
			spans = spans[1:]
		}
		var kind uint8
		if len(spans) > 0 {
			kind = spans[0].Kind
		}
		width := textcol.RuneWidth(r)
		if r == '\t' {
			width = tabSize - col%tabSize
		}
		end := col + min(width, maxCols-col)
		switch {
		case unicode.IsSpace(r):
			active = -1
		case active >= 0 && dst[active].Kind == kind:
			dst[active].End = end
		case col < end:
			active = len(dst)
			dst = append(dst, Run{Start: col, End: end, Kind: kind})
		default:
			active = -1
		}
		col = end
	}
	return dst
}
