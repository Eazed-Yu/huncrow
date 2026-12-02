// Package textcol computes visual columns, rectangular (block) selections and
// block edits over lines of plain text. All functions are pure and safe for
// concurrent use.
package textcol

import (
	"math"
	"unicode/utf8"
)

func runeCols(col int, r rune, tabSize int) int {
	if r == '\t' {
		if tabSize <= 0 {
			tabSize = 4
		}
		return tabSize - col%tabSize
	}
	return RuneWidth(r)
}

func addCols(col, width int) int {
	return col + min(width, math.MaxInt-col)
}

// ColAt returns the visual column of byte offset off in line, clamped to
// [0, len(line)] and snapped back to a rune boundary. Tabs advance to the
// next multiple of tabSize (4 when tabSize <= 0). Each invalid UTF-8 byte
// occupies one column. Visual columns beyond math.MaxInt are capped there.
func ColAt(line string, off, tabSize int) int {
	col := 0
	for i := 0; i < len(line) && i < off; {
		r, size := utf8.DecodeRuneInString(line[i:])
		if size > off-i {
			break
		}
		col = addCols(col, runeCols(col, r, tabSize))
		i += size
	}
	return col
}

// LineCols returns the visual width of line, capped at math.MaxInt.
func LineCols(line string, tabSize int) int {
	return ColAt(line, len(line), tabSize)
}

// ByteAt returns the byte offset for visual column col and the number of
// columns past the end of the line (pad). Inside a wide rune or tab, the
// offset is the start of that rune. Columns <= 0 map to the start of the line.
// At positive columns shared by zero-width runes, ByteAt returns the offset
// after those runes.
func ByteAt(line string, col, tabSize int) (off, pad int) {
	if col <= 0 {
		return 0, 0
	}
	current := 0
	for i, r := range line {
		width := runeCols(current, r, tabSize)
		if width > col-current {
			return i, 0
		}
		current += width
	}
	return len(line), col - current
}

// NextCol returns the next greater visual column on a rune boundary, or
// advances by one column in virtual space. Negative columns return zero.
// Results beyond math.MaxInt are capped there.
func NextCol(line string, col, tabSize int) int {
	if col < 0 {
		return 0
	}
	current := 0
	for _, r := range line {
		width := runeCols(current, r, tabSize)
		if width > col-current {
			return addCols(current, width)
		}
		current += width
	}
	return addCols(col, 1)
}

// PrevCol returns the next smaller visual column on a rune boundary, or
// steps back one column in virtual space. It never returns a negative column.
func PrevCol(line string, col, tabSize int) int {
	if col <= 0 {
		return 0
	}
	current := 0
	for _, r := range line {
		width := runeCols(current, r, tabSize)
		if width >= col-current {
			return current
		}
		current += width
	}
	return col - 1
}
