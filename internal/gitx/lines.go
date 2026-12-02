package gitx

import (
	"bytes"
	"slices"
	"strings"
)

// LineSelection selects zero-based, half-open ranges of Old and New lines.
// Only Old lines can match when the New range is empty. A nonempty New range
// with an empty Old range also matches pure deletions at positions in New from
// NewStart through NewEnd, inclusive. Either side can match a modification
// pair in an equal-length change. Copies of a selection are independent.
type LineSelection struct {
	OldStart, OldEnd, NewStart, NewEnd int
}

// SelectLines returns old with the selected changes from old to new applied.
// Lines keep their terminators, including CRLF and an absent final newline.
// If an unterminated line becomes an interior line, it gains a separator.
// An empty selection returns old as-is. Selecting every change returns new.
func SelectLines(old, new []byte, sel []LineSelection) []byte {
	return selectLines(old, new, sel, false)
}

// selectLines can undo selections on new using the same Old-to-New alignment.
func selectLines(old, new []byte, sel []LineSelection, reverse bool) []byte {
	source := old
	if reverse {
		source = new
	}
	if len(sel) == 0 || bytes.Equal(old, new) {
		return source
	}
	oldText, newText := string(old), string(new)
	selection := lineSelectionWriter{
		old: splitSelectionLines(oldText), new: splitSelectionLines(newText),
		selections: sel, reverse: reverse, result: make([]byte, 0, len(source)),
	}
	oldPos, newPos := 0, 0
	for _, hunk := range LineChanges(selectionDiffText(oldText), selectionDiffText(newText)) {
		selection.writePairs(oldPos, newPos, hunk.BaseStart-oldPos)
		selection.writeHunk(hunk)
		oldPos, newPos = hunk.BaseStart+hunk.BaseCount, hunk.Start+hunk.Count
	}
	selection.writePairs(oldPos, newPos, len(selection.old)-oldPos)
	return selection.result
}

func splitSelectionLines(text string) []string {
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		return lines[:len(lines)-1]
	}
	return lines
}

// LineChanges removes CRs before splitting. Terminate the input for alignment
// so an unterminated line consisting entirely of CRs is still counted.
func selectionDiffText(text string) string {
	if text != "" && !strings.HasSuffix(text, "\n") {
		return text + "\n"
	}
	return text
}

type lineSelectionWriter struct {
	old, new   []string
	selections []LineSelection
	reverse    bool
	result     []byte
	ending     string
}

func (w *lineSelectionWriter) writePairs(oldStart, newStart, count int) {
	for i := range count {
		oldPos, newPos := oldStart+i, newStart+i
		old, new := w.old[oldPos], w.new[newPos]
		// Pairs between hunks may still differ in CRs or the final LF.
		selected := old != new && (w.coversOld(oldPos) || w.coversNew(newPos))
		if selected == w.reverse {
			w.writeLine(old, new)
		} else {
			w.writeLine(new, old)
		}
	}
}

func (w *lineSelectionWriter) writeHunk(h Hunk) {
	if h.BaseCount == h.Count {
		w.writePairs(h.BaseStart, h.Start, h.Count)
		return
	}
	wholeDeletion := h.Kind == Deleted && slices.ContainsFunc(w.selections, func(s LineSelection) bool {
		return s.OldStart == s.OldEnd && s.NewStart < s.NewEnd && s.NewStart <= h.Start && h.Start <= s.NewEnd
	})
	// In unequal-length changes either side can keep lines at each offset.
	for i := range max(h.BaseCount, h.Count) {
		if pos := h.BaseStart + i; i < h.BaseCount && (wholeDeletion || w.coversOld(pos)) == w.reverse {
			w.writeLine(w.old[pos], "")
		}
		if pos := h.Start + i; i < h.Count && w.coversNew(pos) != w.reverse {
			w.writeLine(w.new[pos], "")
		}
	}
}

func (w *lineSelectionWriter) coversOld(pos int) bool {
	return slices.ContainsFunc(w.selections, func(s LineSelection) bool {
		return s.OldStart <= pos && pos < s.OldEnd
	})
}

func (w *lineSelectionWriter) coversNew(pos int) bool {
	return slices.ContainsFunc(w.selections, func(s LineSelection) bool {
		return s.NewStart <= pos && pos < s.NewEnd
	})
}

func (w *lineSelectionWriter) writeLine(line, pair string) {
	if size := len(w.result); size > 0 && w.result[size-1] != '\n' {
		ending := w.ending
		if ending == "" {
			ending = selectionLineEnding(line)
		}
		if ending == "" || w.result[size-1] == '\r' {
			ending = "\n"
		}
		w.result = append(w.result, ending...)
	}
	w.result = append(w.result, line...)
	if ending := selectionLineEnding(line); ending != "" {
		w.ending = ending
	} else if ending := selectionLineEnding(pair); ending != "" {
		w.ending = ending
	}
}

func selectionLineEnding(line string) string {
	switch {
	case strings.HasSuffix(line, "\r\n"):
		return "\r\n"
	case strings.HasSuffix(line, "\n"):
		return "\n"
	default:
		return ""
	}
}
