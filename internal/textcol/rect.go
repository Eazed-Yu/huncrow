package textcol

// Lines is a read-only view of text lines. Line returns line i without its
// terminator. A Lines shared between goroutines must support concurrent reads.
type Lines interface {
	LineCount() int
	Line(i int) string
}

// Span is one line of a rectangular selection. Anchor and Head are byte
// offsets within Line. Pad counts missing spaces to the block's left column
// when Anchor and Head both lie at the end of a shorter line.
type Span struct {
	Line         int
	Anchor, Head int
	Pad          int
}

// MaxCols returns the largest LineCols between lines a and b, inclusive. Both
// endpoints are clamped to the text and may be given in either order.
func MaxCols(l Lines, a, b, tabSize int) int {
	last := l.LineCount() - 1
	if last < 0 {
		return 0
	}
	a, b = clampLine(a, last), clampLine(b, last)
	width := 0
	for line := min(a, b); line <= max(a, b); line++ {
		width = max(width, LineCols(l.Line(line), tabSize))
	}
	return width
}

// Rect returns one span per line from the anchor to the head, inclusive, with
// the head line last. Lines are clamped to the text. Short lines retain their
// span and record virtual space in Pad. A text with zero lines yields nil.
func Rect(l Lines, anchorLine, anchorCol, headLine, headCol, tabSize int) []Span {
	last := l.LineCount() - 1
	if last < 0 {
		return nil
	}
	anchorLine, headLine = clampLine(anchorLine, last), clampLine(headLine, last)
	step := 1
	if anchorLine > headLine {
		step = -1
	}
	spans := make([]Span, (headLine-anchorLine)*step+1)
	for i := range spans {
		line := anchorLine + i*step
		text := l.Line(line)
		anchor, anchorPad := ByteAt(text, anchorCol, tabSize)
		head, headPad := ByteAt(text, headCol, tabSize)
		spans[i] = Span{Line: line, Anchor: anchor, Head: head, Pad: min(anchorPad, headPad)}
	}
	return spans
}

func clampLine(line, last int) int {
	return min(max(line, 0), last)
}
