package app

import (
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/gitx"
)

type mergeRange struct{ start, end int }

func (r mergeRange) count() int { return r.end - r.start }

const (
	mergeOurs = iota
	mergeResult
	mergeTheirs
)

type mergeChoice uint8

const (
	mergePending mergeChoice = iota
	mergeTake
	mergeIgnore
)

type mergeBlock struct {
	kind      gitx.ChunkKind
	base      string
	lines     [3]mergeRange
	choice    [3]mergeChoice
	edited    bool
	automatic bool
}

func (b mergeBlock) supports(side int) bool {
	return side != mergeResult && (b.kind == gitx.ChunkBoth || b.kind == gitx.ChunkConflict ||
		side == mergeOurs && b.kind == gitx.ChunkOurs || side == mergeTheirs && b.kind == gitx.ChunkTheirs)
}

func (b mergeBlock) pending(side int) bool {
	return b.supports(side) && !b.edited && !b.automatic && b.choice[side] == mergePending &&
		(b.kind != gitx.ChunkBoth || b.choice[mergeOurs] != mergeTake && b.choice[mergeTheirs] != mergeTake)
}

func (b mergeBlock) remaining() bool { return b.pending(mergeOurs) || b.pending(mergeTheirs) }

type mergeModel struct {
	result      *editor.Buffer
	lineEnding  string
	blocks      []mergeBlock
	text        [3]string
	offsets     [3][]int
	simple      [][]byte
	seenVersion uint64
	changed     bool
}

func mergeOffsets(text string) []int {
	offsets := []int{0}
	for line := range strings.SplitAfterSeq(text, "\n") {
		if line != "" {
			offsets = append(offsets, offsets[len(offsets)-1]+len(line))
		}
	}
	return offsets
}

func newMergeModel(base, ours, theirs, lineEnding string) *mergeModel {
	analysis := gitx.ResolveSimple([]byte(base), []byte(ours), []byte(theirs))
	m := &mergeModel{lineEnding: lineEnding, text: [3]string{ours, base, theirs}, simple: analysis.Resolved}
	rawBase := strings.ReplaceAll(base, "\n", lineEnding)
	m.result = editor.NewBuffer(rawBase)
	if m.result.LineEnding() != lineEnding {
		m.result.SetLineEnding(lineEnding)
		m.result.MarkSaved()
	}
	for side, text := range m.text {
		m.offsets[side] = mergeOffsets(text)
	}
	m.seenVersion = m.result.Version()
	for _, chunk := range analysis.Chunks {
		offsets := m.offsets[mergeResult]
		m.blocks = append(m.blocks, mergeBlock{kind: chunk.Kind, base: base[offsets[chunk.BaseStart]:offsets[chunk.BaseEnd]], lines: [3]mergeRange{
			{chunk.OursStart, chunk.OursEnd}, {chunk.BaseStart, chunk.BaseEnd}, {chunk.TheirsStart, chunk.TheirsEnd},
		}})
	}
	return m
}

func (m *mergeModel) remaining() (conflicts, changes int) {
	for _, b := range m.blocks {
		if b.remaining() {
			if b.kind == gitx.ChunkConflict {
				conflicts++
			} else {
				changes++
			}
		}
	}
	return
}

func (m *mergeModel) choose(i, side int, choice mergeChoice) bool {
	m.syncManual()
	b := &m.blocks[i]
	if !b.pending(side) {
		return false
	}
	b.choice[side] = choice
	m.changed = true
	if choice == mergeIgnore {
		return true
	}
	ours, theirs := m.chosenText(b, mergeOurs), m.chosenText(b, mergeTheirs)
	if ours != "" && theirs != "" && !strings.HasSuffix(ours, "\n") {
		ours += "\n"
	}
	m.replace(i, ours+theirs)
	return true
}

func (m *mergeModel) chosenText(b *mergeBlock, side int) string {
	if b.choice[side] != mergeTake {
		return ""
	}
	return m.blockText(b, side)
}

func (m *mergeModel) blockText(b *mergeBlock, side int) string {
	r := b.lines[side]
	return m.text[side][m.offsets[side][r.start]:m.offsets[side][r.end]]
}

func (m *mergeModel) applyNonConflicting(side int) {
	m.result.Transact(func() {
		for i := range m.blocks {
			if m.blocks[i].kind == gitx.ChunkConflict {
				continue
			}
			for _, candidate := range []int{mergeOurs, mergeTheirs} {
				if side == mergeResult || side == candidate {
					m.choose(i, candidate, mergeTake)
				}
			}
		}
	})
}

func (m *mergeModel) resolveSimple() {
	m.syncManual()
	m.result.Transact(func() {
		for i := range m.blocks {
			b := &m.blocks[i]
			if b.kind == gitx.ChunkConflict && !b.edited && !b.automatic && b.choice == [3]mergeChoice{} && m.simple[i] != nil {
				b.automatic, m.changed = true, true
				m.replace(i, string(m.simple[i]))
			}
		}
	})
}

func (m *mergeModel) canResolveSimple() bool {
	for i, b := range m.blocks {
		if b.kind == gitx.ChunkConflict && !b.edited && !b.automatic && b.choice == [3]mergeChoice{} && m.simple[i] != nil {
			return true
		}
	}
	return false
}

func (m *mergeModel) replace(i int, next string) {
	r := m.blocks[i].lines[mergeResult]
	text, offsets := m.text[mergeResult], m.offsets[mergeResult]
	a, b := offsets[r.start], offsets[r.end]
	if next != "" && b < len(text) && !strings.HasSuffix(next, "\n") {
		next += "\n"
	}
	count := len(mergeOffsets(next)) - 1
	if next != "" && a > 0 && text[a-1] != '\n' {
		next = "\n" + next
	}
	m.result.Edit(editor.Edit{Start: a, End: b, Text: strings.ReplaceAll(next, "\n", m.lineEnding)})
	m.rememberResult()
	delta := count - r.count()
	m.blocks[i].lines[mergeResult].end += delta
	for j := i + 1; j < len(m.blocks); j++ {
		m.blocks[j].lines[mergeResult].start += delta
		m.blocks[j].lines[mergeResult].end += delta
	}
}

func (m *mergeModel) rememberResult() {
	m.text[mergeResult] = m.result.String()
	m.offsets[mergeResult] = mergeOffsets(m.text[mergeResult])
	m.seenVersion = m.result.Version()
}

func (m *mergeModel) syncManual() {
	if m.seenVersion == m.result.Version() {
		return
	}
	// The public Buffer API exposes versions and snapshots. Re-align the
	// previous result with the current one, retaining the original side ranges.
	previous := m.text[mergeResult]
	m.rememberResult()
	chunks := gitx.Merge3([]byte(previous), []byte(m.text[mergeResult]), []byte(previous))
	if len(m.blocks) == 0 && len(chunks) > 0 {
		m.blocks = append(m.blocks, mergeBlock{})
		m.simple = append(m.simple, nil)
	}
	for i := len(chunks) - 1; i >= 0; i-- {
		c := chunks[i]
		if c.Kind != gitx.ChunkSame {
			m.trackEdit(mergeRange{c.BaseStart, c.BaseEnd}, c.OursEnd-c.OursStart)
		}
	}
	m.reconcileManualBlocks()
}

func (m *mergeModel) trackEdit(old mergeRange, count int) {
	delta := count - old.count()
	if old.count() == 0 {
		// An insertion at a boundary belongs to the next block, or to
		// the final block at EOF. A zero-line conflict can own the edit.
		i := 0
		for i < len(m.blocks)-1 {
			r := m.blocks[i].lines[mergeResult]
			if r.end > old.start || r.start == old.start {
				break
			}
			i++
		}
		r := m.blocks[i].lines[mergeResult]
		if i > 0 && r.count() > 0 && r.start == old.start && m.blocks[i-1].kind == gitx.ChunkSame {
			i--
		}
		m.blocks[i].edited = true
		m.blocks[i].lines[mergeResult].end += delta
		for j := i + 1; j < len(m.blocks); j++ {
			m.blocks[j].lines[mergeResult].start += delta
			m.blocks[j].lines[mergeResult].end += delta
		}
		return
	}
	for i := range m.blocks {
		b := &m.blocks[i]
		r := &b.lines[mergeResult]
		switch {
		case r.end <= old.start:
		case r.start >= old.end:
			r.start, r.end = r.start+delta, r.end+delta
		default:
			b.edited = true
			if r.start > old.start {
				r.start = old.start + min(count, r.start-old.start)
			}
			if r.end < old.end {
				r.end = old.start + min(count, r.end-old.start)
			} else {
				r.end += delta
			}
		}
	}
}
