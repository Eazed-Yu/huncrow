package gitx

import (
	"slices"
	"strings"
)

// ChunkKind identifies which sides changed a run of lines. It is a value type.
type ChunkKind int

const (
	ChunkSame ChunkKind = iota
	ChunkOurs
	ChunkTheirs
	ChunkBoth
	ChunkConflict
)

// Chunk holds zero-based, half-open line ranges. Copies are independent.
type Chunk struct {
	Kind                                                           ChunkKind
	BaseStart, BaseEnd, OursStart, OursEnd, TheirsStart, TheirsEnd int
}

// Merge3 aligns ours and theirs against base and returns chunks covering all
// three inputs in order. Lines keep their terminators, including CRLF.
func Merge3(base, ours, theirs []byte) []Chunk {
	return merge3Lines(mergeLines(base), mergeLines(ours), mergeLines(theirs))
}

func mergeLines(data []byte) []string {
	return splitSelectionLines(string(data))
}

func merge3Lines(base, ours, theirs []string) []Chunk {
	edits := mergeEdits{
		base: base, sides: [2][]string{ours, theirs},
		pending: [2][]Hunk{mergeLineChanges(base, ours), mergeLineChanges(base, theirs)},
	}
	var chunks []Chunk
	var positions mergePositions
	for first, ok := edits.peek(); ok; first, ok = edits.peek() {
		if gap := first.BaseStart - positions.base; gap > 0 {
			chunks = append(chunks, positions.advance(gap, [2]int{gap, gap}))
		}
		span := edits.takeSpan(first)
		count := span.end - first.BaseStart
		chunk := positions.advance(count, [2]int{count + span.delta[0], count + span.delta[1]})
		chunk.Kind = mergeChunkKind(base[chunk.BaseStart:chunk.BaseEnd], ours[chunk.OursStart:chunk.OursEnd], theirs[chunk.TheirsStart:chunk.TheirsEnd])
		chunks = append(chunks, chunk)
	}
	if tail := len(base) - positions.base; tail > 0 {
		chunks = append(chunks, positions.advance(tail, [2]int{tail, tail}))
	}
	return chunks
}

func mergeChunkKind(base, ours, theirs []string) ChunkKind {
	if slices.Equal(ours, theirs) {
		if slices.Equal(base, ours) {
			return ChunkSame
		}
		return ChunkBoth
	}
	if slices.Equal(base, ours) {
		return ChunkTheirs
	}
	if slices.Equal(base, theirs) {
		return ChunkOurs
	}
	return ChunkConflict
}

func mergeUnterminated(lines []string) bool {
	return len(lines) > 0 && !strings.HasSuffix(lines[len(lines)-1], "\n")
}

// Use the LineChanges alignment on complete lines so CR and a missing final
// newline remain significant in a three-way merge.
func mergeLineChanges(base, current []string) []Hunk {
	diff := lineDiff{base: base, current: current}
	span := diff.trim(lineSpan{baseEnd: len(base), currentEnd: len(current)})
	if span.oneSideEmpty() {
		diff.add(span)
	} else if !diff.myers(span) {
		diff.patience(span)
	}
	return compactMergeHunks(diff)
}

// Normalize equivalent placements so adding or removing a repeated line on
// both sides can align to the same base position even with other nearby edits.
func compactMergeHunks(diff lineDiff) []Hunk {
	hunks := diff.hunks
	diff.hunks = diff.hunks[:0]
	for i := 0; i < len(hunks); {
		hunk := hunks[i]
		span := lineSpan{
			baseStart:    hunk.BaseStart,
			baseEnd:      hunk.BaseStart + hunk.BaseCount,
			currentStart: hunk.Start,
			currentEnd:   hunk.Start + hunk.Count,
		}
		i++
		for {
			limit := len(diff.base)
			if i < len(hunks) {
				limit = hunks[i].BaseStart
			}
			if span.baseEnd < limit && diff.base[span.baseStart] == diff.current[span.currentStart] {
				span.baseStart++
				span.baseEnd++
				span.currentStart++
				span.currentEnd++
				continue
			}
			if i == len(hunks) || span.baseEnd != limit {
				break
			}
			// Shifting consumed the unchanged gap. Compact the joined edit.
			span.baseEnd += hunks[i].BaseCount
			span.currentEnd += hunks[i].Count
			i++
		}
		diff.add(span)
	}
	return diff.hunks
}

type mergePositions struct {
	base, ours, theirs int
}

func (p *mergePositions) advance(baseCount int, sideCounts [2]int) Chunk {
	chunk := Chunk{BaseStart: p.base, OursStart: p.ours, TheirsStart: p.theirs}
	p.base += baseCount
	p.ours += sideCounts[0]
	p.theirs += sideCounts[1]
	chunk.BaseEnd, chunk.OursEnd, chunk.TheirsEnd = p.base, p.ours, p.theirs
	return chunk
}

type mergeEdit struct {
	Hunk
	side int
}

type mergeEdits struct {
	base    []string
	sides   [2][]string
	pending [2][]Hunk
}

func (p *mergeEdits) peek() (mergeEdit, bool) {
	ours, theirs := p.pending[0], p.pending[1]
	if len(ours) > 0 && (len(theirs) == 0 || mergeHunkBefore(ours[0], theirs[0])) {
		return mergeEdit{Hunk: ours[0]}, true
	}
	if len(theirs) > 0 {
		return mergeEdit{Hunk: theirs[0], side: 1}, true
	}
	return mergeEdit{}, false
}

func mergeHunkBefore(a, b Hunk) bool {
	// Process an insertion before a replacement that starts at its anchor.
	return a.BaseStart < b.BaseStart || (a.BaseStart == b.BaseStart && a.BaseCount <= b.BaseCount)
}

type mergeEditSpan struct {
	end   int
	delta [2]int
}

func (p *mergeEdits) takeSpan(first mergeEdit) mergeEditSpan {
	var span mergeEditSpan
	for edit := first; ; {
		span.end = max(span.end, edit.BaseStart+edit.BaseCount)
		span.delta[edit.side] += edit.Count - edit.BaseCount
		p.pending[edit.side] = p.pending[edit.side][1:]
		next, ok := p.peek()
		if !ok || next.BaseStart > span.end {
			return span
		}
		if next.BaseStart == span.end && !p.joinTouching(first, next) {
			return span
		}
		edit = next
	}
}

func (p *mergeEdits) joinTouching(first, next mergeEdit) bool {
	if next.BaseStart == len(p.base) && mergeUnterminated(p.sides[1-next.side]) {
		// An EOF insertion cannot follow a final line whose other side removed its LF.
		return true
	}
	if first.BaseStart != next.BaseStart {
		return false
	}
	if next.BaseCount == 0 {
		return true
	}
	// An adjacent duplicate can be aligned as either an insertion or a
	// retained line. Review it with a deletion at the shared anchor.
	anchor := first.BaseStart
	return first.BaseCount == 0 && next.Count == 0 && anchor > 0 &&
		p.sides[first.side][first.Start] == p.base[anchor-1]
}
