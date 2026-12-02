package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/gitx"
)

// selectionForHunk checks that Git's line alignment applies the same
// visible change as the viewer, including repeated lines and a final LF.
func selectionForHunk(old, new string, editable bool, sel gitx.LineSelection) (gitx.LineSelection, bool) {
	view := editor.DiffState{Old: editor.NewBuffer(old), New: editor.NewBuffer(new), Editable: editable}
	i := slices.IndexFunc(view.Hunks(), func(h editor.DiffHunk) bool { return hunkSelection(h) == sel })
	if i < 0 {
		return sel, false
	}
	want := new
	if old != "" && new != "" {
		view.Accept(i)
		want = view.Old.String()
	}
	matches := func(candidate gitx.LineSelection) bool {
		return string(gitx.SelectLines([]byte(old), []byte(new), []gitx.LineSelection{candidate})) == want
	}
	if matches(sel) {
		return sel, want != old
	}
	if tail, ok := finalNewlineSelection(old, new); ok && matches(tail) {
		return tail, true
	}
	for _, h := range gitx.LineChanges(old, new) {
		candidate := gitxHunkSelection(h)
		if h.BaseCount == sel.OldEnd-sel.OldStart && h.Count == sel.NewEnd-sel.NewStart && matches(candidate) {
			return candidate, true
		}
	}
	return sel, false
}

func revertViewerHunk(view *editor.DiffState, i int) {
	if view.New.Len() == 0 || view.Old.Len() == 0 {
		view.New.Edit(editor.Edit{Start: 0, End: view.New.Len(), Text: view.Old.String()})
		return
	}
	view.Revert(i)
}

func gitxHunkSelection(h gitx.Hunk) gitx.LineSelection {
	return gitx.LineSelection{OldStart: h.BaseStart, OldEnd: h.BaseStart + h.BaseCount, NewStart: h.Start, NewEnd: h.Start + h.Count}
}

func finalNewlineSelection(old, new string) (gitx.LineSelection, bool) {
	if strings.HasSuffix(old, "\n") == strings.HasSuffix(new, "\n") {
		return gitx.LineSelection{}, false
	}
	oldEnd, newEnd := len(gitTextLines(old)), len(gitTextLines(new))
	if oldEnd == 0 || newEnd == 0 {
		return gitx.LineSelection{}, false
	}
	return gitx.LineSelection{OldStart: oldEnd - 1, OldEnd: oldEnd, NewStart: newEnd - 1, NewEnd: newEnd}, true
}

// Editable MyGo diffs may show the virtual line after a final LF. Git
// stores that LF with the preceding line.
func selectionWithVirtualLine(old, new string, sel gitx.LineSelection) (gitx.LineSelection, bool) {
	tail, ok := finalNewlineSelection(old, new)
	if !ok {
		return sel, true
	}
	switch {
	case strings.HasSuffix(old, "\n") && sel.OldStart == tail.OldEnd && sel.OldEnd > sel.OldStart:
		if strings.TrimSuffix(old, "\n") != new {
			return sel, false
		}
		sel.OldStart, sel.OldEnd = tail.OldStart, tail.OldEnd
	case strings.HasSuffix(new, "\n") && sel.NewStart == tail.NewEnd && sel.NewEnd > sel.NewStart:
		if strings.TrimSuffix(new, "\n") != old {
			return sel, false
		}
		sel.NewStart, sel.NewEnd = tail.NewStart, tail.NewEnd
	}
	return sel, true
}

func gitTextLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.SplitAfter(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// revertSelectedText applies the reverse of the original alignment.
// Unequal hunks can keep lines from both sides, in their original order.
func revertSelectedText(old, new string, selection gitx.LineSelection) string {
	a, b := gitTextLines(old), gitTextLines(new)
	var output strings.Builder
	output.Grow(len(new))
	appendLine := func(s string) {
		if output.Len() > 0 && !strings.HasSuffix(output.String(), "\n") {
			output.WriteByte('\n')
		}
		output.WriteString(s)
	}
	oldSelected := func(i int) bool { return selection.OldStart <= i && i < selection.OldEnd }
	newSelected := func(i int) bool { return selection.NewStart <= i && i < selection.NewEnd }
	oldPos, newPos := 0, 0
	appendPairs := func(n int) {
		for range n {
			if oldSelected(oldPos) || newSelected(newPos) {
				appendLine(a[oldPos])
			} else {
				appendLine(b[newPos])
			}
			oldPos, newPos = oldPos+1, newPos+1
		}
	}
	for _, h := range gitx.LineChanges(old, new) {
		appendPairs(h.BaseStart - oldPos)
		if h.BaseCount == h.Count {
			appendPairs(h.Count)
			continue
		}
		deleted := h.Count == 0 && selection.OldStart == selection.OldEnd && selection.NewStart < selection.NewEnd &&
			selection.NewStart <= h.Start && h.Start <= selection.NewEnd
		for i := range max(h.BaseCount, h.Count) {
			if i < h.BaseCount && (deleted || oldSelected(h.BaseStart+i)) {
				appendLine(a[h.BaseStart+i])
			}
			if i < h.Count && !newSelected(h.Start+i) {
				appendLine(b[h.Start+i])
			}
		}
		oldPos, newPos = h.BaseStart+h.BaseCount, h.Start+h.Count
	}
	appendPairs(len(a) - oldPos)
	return output.String()
}
