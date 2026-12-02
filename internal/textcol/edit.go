package textcol

import (
	"cmp"
	"slices"
	"strings"
)

// Edit replaces bytes [Start, End) of line Line of the original text with
// Text. Offsets refer to the original text. Returned edits are non-overlapping
// and sorted by (Line, Start). Apply them in reverse order when editing in place.
type Edit struct {
	Line, Start, End int
	Text             string
}

// Caret is the line and byte offset in the text after the edits.
type Caret struct{ Line, Col int }

// ReplaceSpans replaces each span with its matching text, broadcasting one
// text when len(texts) is one. Virtual spans are padded with spaces. Carets
// follow the inserted text and are returned in the original span order.
// Empty span lists, mismatched text counts, line breaks, and invalid or
// overlapping spans yield no edits and ok=false.
func ReplaceSpans(spans []Span, texts []string) (edits []Edit, carets []Caret, ok bool) {
	if len(spans) == 0 || (len(texts) != 1 && len(texts) != len(spans)) || slices.ContainsFunc(texts, hasLineBreak) {
		return nil, nil, false
	}
	type indexedEdit struct {
		Edit
		index int
	}
	ordered := make([]indexedEdit, len(spans))
	for i, span := range spans {
		start, end := min(span.Anchor, span.Head), max(span.Anchor, span.Head)
		if span.Line < 0 || start < 0 || span.Pad < 0 || (span.Pad > 0 && start != end) {
			return nil, nil, false
		}
		text := strings.Repeat(" ", span.Pad) + texts[min(i, len(texts)-1)]
		ordered[i] = indexedEdit{Edit: Edit{Line: span.Line, Start: start, End: end, Text: text}, index: i}
	}
	slices.SortStableFunc(ordered, func(a, b indexedEdit) int {
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Start, b.Start); c != 0 {
			return c
		}
		// Insertions at a replacement's start precede the replacement.
		return cmp.Compare(a.End, b.End)
	})
	edits, carets = make([]Edit, len(spans)), make([]Caret, len(spans))
	line, end, delta := -1, 0, 0
	for i, entry := range ordered {
		if entry.Line != line {
			line, end, delta = entry.Line, 0, 0
		}
		if entry.Start < end {
			return nil, nil, false
		}
		edits[i] = entry.Edit
		delta += len(entry.Text) - (entry.End - entry.Start)
		carets[entry.index] = Caret{Line: line, Col: entry.End + delta}
		end = entry.End
	}
	return edits, carets, true
}

func hasLineBreak(text string) bool {
	return strings.ContainsAny(text, "\r\n")
}

// SplitLines normalizes CRLF and CR to LF and drops one trailing newline
// before splitting the clipboard text. An empty string yields nil.
func SplitLines(text string) []string {
	if text == "" {
		return nil
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// Distribute returns the clipboard lines if there are exactly n of them and
// n is at least two.
func Distribute(text string, n int) ([]string, bool) {
	if n < 2 {
		return nil, false
	}
	lines := SplitLines(text)
	if len(lines) != n {
		return nil, false
	}
	return lines, true
}

// PasteBlock inserts one block item per line at the given visual column and
// pads short and newly appended lines with spaces. The returned caret follows
// the last inserted item. A zero-line text accepts an insertion starting at
// line zero, anchored at byte offset zero.
// An empty block, line breaks in a block item, or an invalid starting line
// yields no edits and ok=false.
func PasteBlock(l Lines, line, col, tabSize int, block []string) (edits []Edit, caret Caret, ok bool) {
	lineCount := l.LineCount()
	if len(block) == 0 || line < 0 || line >= max(1, lineCount) || slices.ContainsFunc(block, hasLineBreak) {
		return nil, Caret{}, false
	}
	existing := min(len(block), lineCount-line)
	edits = make([]Edit, 0, min(len(block), existing+1))
	for i, value := range block[:existing] {
		off, pad := ByteAt(l.Line(line+i), col, tabSize)
		text := strings.Repeat(" ", pad) + value
		edits = append(edits, Edit{Line: line + i, Start: off, End: off, Text: text})
		caret = Caret{Line: line + i, Col: off + len(text)}
	}
	if existing == len(block) {
		return edits, caret, true
	}

	var tail Edit
	var text strings.Builder
	if lineCount > 0 {
		lastLine := lineCount - 1
		end := len(l.Line(lastLine))
		tail = Edit{Line: lastLine, Start: end, End: end}
		text.WriteByte('\n')
	}
	padding := strings.Repeat(" ", max(0, col))
	for i, value := range block[existing:] {
		if i > 0 {
			text.WriteByte('\n')
		}
		text.WriteString(padding)
		text.WriteString(value)
	}
	tail.Text = text.String()
	caret = Caret{Line: line + len(block) - 1, Col: len(padding) + len(block[len(block)-1])}
	return append(edits, tail), caret, true
}
