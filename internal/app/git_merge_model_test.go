package app

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/gitx"
)

func TestMergeModelChoosesBothSidesInSideOrder(t *testing.T) {
	for _, order := range [][2]int{{mergeOurs, mergeTheirs}, {mergeTheirs, mergeOurs}} {
		m := newMergeModel("base", "ours", "theirs", "\n")
		if len(m.blocks) != 1 || m.blocks[0].kind != gitx.ChunkConflict || m.result.String() != "base" {
			t.Fatalf("initial merge = %q, %#v", m.result.String(), m.blocks)
		}
		if !m.choose(0, order[0], mergeTake) || !m.choose(0, order[1], mergeTake) {
			t.Fatalf("could not apply sides %v", order)
		}
		if got := m.result.String(); got != "ours\ntheirs" {
			t.Fatalf("order %v produced %q", order, got)
		}
		if c, n := m.remaining(); c != 0 || n != 0 || !m.changed {
			t.Fatalf("processed merge has remaining (%d, %d), changed=%v", c, n, m.changed)
		}
	}
	m := newMergeModel("base\n", "ours\n", "theirs\n", "\n")
	if !m.choose(0, mergeOurs, mergeIgnore) || !m.choose(0, mergeTheirs, mergeIgnore) || m.result.String() != "base\n" {
		t.Fatalf("ignoring both retained %q", m.result.String())
	}
}

func TestMergeModelNonConflictingAndSimple(t *testing.T) {
	base := "shared\nbase1\nanchor\nbase2\nanchor2\nbase3\nanchor3\nshared2\n"
	ours := "shared\nours\nanchor\nbase2\nanchor2\nboth\nanchor3\nshared2\n"
	theirs := "shared\nbase1\nanchor\ntheirs\nanchor2\nboth\nanchor3\nshared2\n"
	for _, tc := range []struct {
		side int
		text string
		left int
	}{
		{mergeOurs, ours, 1},
		{mergeTheirs, theirs, 1},
		{mergeResult, "shared\nours\nanchor\ntheirs\nanchor2\nboth\nanchor3\nshared2\n", 0},
	} {
		m := newMergeModel(base, ours, theirs, "\n")
		if conflicts, changes := m.remaining(); conflicts != 0 || changes != 3 {
			t.Fatalf("initial counts = %d, %d", conflicts, changes)
		}
		m.applyNonConflicting(tc.side)
		if got := m.result.String(); got != tc.text {
			t.Errorf("side %d = %q, want %q", tc.side, got, tc.text)
		}
		if _, changes := m.remaining(); changes != tc.left {
			t.Errorf("side %d has %d unresolved changes, want %d", tc.side, changes, tc.left)
		}
	}
	m := newMergeModel("", "ours\n", "theirs\n", "\r\n")
	if m.result.String() != "" || !m.canResolveSimple() {
		t.Fatal("empty base did not yield a simple insertion conflict")
	}
	m.resolveSimple()
	var bytes bytes.Buffer
	if _, err := m.result.WriteTo(&bytes); err != nil {
		t.Fatal(err)
	}
	if got := bytes.String(); got != "ours\r\ntheirs\r\n" {
		t.Fatalf("auto-resolved output = %q", got)
	}
}

func TestMergeModelTracksManualEditsAndAlignment(t *testing.T) {
	m := newMergeModel("L\nL\ntail\n", "L\nours\nmore\ntail\n", "L\ntheirs\ntail\n", "\n")
	tab := &gitMergeTab{model: m, linePx: 1}
	for side, text := range m.text {
		buf := editor.NewBuffer(text)
		tab.views[side] = &editor.DiffState{New: buf, Editable: side == mergeResult}
	}
	tops, padding := tab.mergeAlignment()
	if !slices.Equal(tops, []int{0, 1, 3, 4}) || len(padding[mergeResult]) != 1 ||
		padding[mergeResult][0].Line != 1 || padding[mergeResult][0].Height != 1 {
		t.Fatalf("aligned rows = %v, padding=%v", tops, padding)
	}

	old := m.result.Snapshot()
	m.result.Edit(editor.Edit{Start: 0, End: 2})
	m.followEdits(old, m.result.Snapshot(), []editor.Change{{OldStart: 0, OldEnd: 2, NewStart: 0, NewEnd: 0}})
	if r := m.blocks[1].lines[mergeResult]; r != (mergeRange{0, 1}) || !m.blocks[1].pending(mergeOurs) {
		t.Fatalf("conflict failed to move after deleting the identical preceding line: %+v", m.blocks[1])
	}
	if !m.choose(1, mergeOurs, mergeTake) || m.result.String() != "ours\nmore\ntail\n" {
		t.Fatalf("applying relocated block left %q", m.result.String())
	}

	m = newMergeModel("before\nbase\nafter\n", "before\nours\nafter\n", "before\ntheirs\nafter\n", "\n")
	m.result.Edit(editor.Edit{Start: 7, End: 7, Text: "inserted\n"})
	m.syncManual()
	if m.blocks[1].lines[mergeResult] != (mergeRange{2, 3}) || !m.blocks[1].pending(mergeOurs) {
		t.Fatalf("adding a preceding line lost the original block: %+v", m.blocks[1])
	}
	m.result.Edit(editor.Edit{Start: 0, End: m.result.Len(), Text: "user\n"})
	m.syncManual()
	if m.choose(1, mergeOurs, mergeTake) || m.result.String() != "user\n" {
		t.Fatalf("a block action overwrote manual edits spanning multiple chunks: %q", m.result.String())
	}
}

func TestMergeResolutionEncodings(t *testing.T) {
	for _, enc := range []document.Encoding{document.UTF8, document.UTF8BOM, document.UTF16LE, document.UTF16BE,
		document.GBK, document.GB18030, document.Big5, document.ShiftJIS, document.Latin1} {
		text := "file\r\nend"
		switch enc {
		case document.GBK, document.GB18030, document.Big5:
			text = "文件\r\nend"
		case document.ShiftJIS:
			text = "日本語\r\nend"
		case document.Latin1:
			text = "André\r\nend"
		}
		data, err := encodeMergeText(text, enc)
		if err != nil {
			t.Fatal(err)
		}
		versions := gitx.ConflictVersions{Ours: data, Theirs: data, Worktree: data, InOurs: true, InTheirs: true, InWorktree: true}
		decoded, ok := readMergeText("a.txt", versions, enc)
		if !ok || decoded.encoding != enc || decoded.ending != "\r\n" {
			t.Errorf("%s input did not round-trip: %+v, ok=%t", enc, decoded, ok)
		}
	}
	if _, err := encodeMergeText("日本語", document.Latin1); !errors.Is(err, document.ErrUnsupported) {
		t.Fatalf("unrepresentable text: %v", err)
	}
	if !gitConflictMarkers([]byte("\xef\xbb\xbf<<<<<<< ours\nunfinished\n")) {
		t.Fatal("incomplete first-line marker after UTF-8 BOM was missed")
	}
}

func TestMergeModelUndoRestoresBlockActions(t *testing.T) {
	m := newMergeModel("base\n", "ours\n", "theirs\n", "\n")
	if !m.choose(0, mergeOurs, mergeTake) || !m.result.Undo() {
		t.Fatal("could not undo the choice")
	}
	m.syncManual()
	if m.changed || !m.blocks[0].pending(mergeOurs) || !m.blocks[0].pending(mergeTheirs) {
		t.Fatalf("undo kept choice state: %+v", m.blocks[0])
	}
	if !m.result.Redo() {
		t.Fatal("could not redo the choice")
	}
	m.syncManual()
	if !m.changed || m.blocks[0].pending(mergeOurs) || !m.blocks[0].pending(mergeTheirs) {
		t.Fatalf("redo lost choice state: %+v", m.blocks[0])
	}
}
