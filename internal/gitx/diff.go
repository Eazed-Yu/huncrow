package gitx

import (
	"sort"
	"strings"
)

// HunkKind identifies the type of a changed line range.
type HunkKind uint8

const (
	Added HunkKind = iota + 1
	Modified
	Deleted
)

// Hunk is a change between zero-based ranges in the current and base text.
// A deletion has Count zero and Start at the point where the lines were removed.
type Hunk struct {
	Kind                 HunkKind
	Start, Count         int
	BaseStart, BaseCount int
}

// LineChanges returns changed ranges in current line order. CR characters and
// the presence of a final line terminator do not affect line comparisons.
// Dense regions without reliable anchors are compared at matching positions
// when lengths agree. A region with different lengths can become one change.
func LineChanges(base, current string) []Hunk {
	if base == current {
		return nil
	}

	diff := lineDiff{base: textLines(base), current: textLines(current)}
	span := diff.trim(lineSpan{baseEnd: len(diff.base), currentEnd: len(diff.current)})
	if span.oneSideEmpty() {
		diff.add(span)
	} else if !diff.myers(span) {
		diff.patience(span)
	}
	return diff.hunks
}

func textLines(text string) []string {
	text = strings.ReplaceAll(text, "\r", "")
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

type lineDiff struct {
	base, current []string
	hunks         []Hunk
}

type lineSpan struct {
	baseStart, baseEnd       int
	currentStart, currentEnd int
}

func (s lineSpan) oneSideEmpty() bool {
	return s.baseStart == s.baseEnd || s.currentStart == s.currentEnd
}

func (d *lineDiff) trim(s lineSpan) lineSpan {
	for !s.oneSideEmpty() && d.base[s.baseStart] == d.current[s.currentStart] {
		s.baseStart++
		s.currentStart++
	}
	for !s.oneSideEmpty() && d.base[s.baseEnd-1] == d.current[s.currentEnd-1] {
		s.baseEnd--
		s.currentEnd--
	}
	return s
}

func (d *lineDiff) add(s lineSpan) {
	count, baseCount := s.currentEnd-s.currentStart, s.baseEnd-s.baseStart
	if count == 0 && baseCount == 0 {
		return
	}

	next := Hunk{Start: s.currentStart, Count: count, BaseStart: s.baseStart, BaseCount: baseCount}
	if n := len(d.hunks); n > 0 {
		last := d.hunks[n-1]
		if last.Start+last.Count == next.Start && last.BaseStart+last.BaseCount == next.BaseStart {
			next.Start, next.Count = last.Start, last.Count+next.Count
			next.BaseStart, next.BaseCount = last.BaseStart, last.BaseCount+next.BaseCount
			d.hunks = d.hunks[:n-1]
		}
	}
	switch {
	case next.Count == 0:
		next.Kind = Deleted
	case next.BaseCount == 0:
		next.Kind = Added
	default:
		next.Kind = Modified
	}
	d.hunks = append(d.hunks, next)
}

const maxMyersDistance = 64

// myers finds a shortest edit path for a small change, even among repeated
// lines. Limit both the number of edit steps and the line comparisons.
func (d *lineDiff) myers(s lineSpan) bool {
	base, current := d.base[s.baseStart:s.baseEnd], d.current[s.currentStart:s.currentEnd]
	if delta := len(base) - len(current); delta > maxMyersDistance || delta < -maxMyersDistance {
		return false
	}

	// Row k holds the furthest base position for each possible deletion
	// count after k edits. The remaining edits are insertions.
	var trace [(maxMyersDistance + 1) * (maxMyersDistance + 2) / 2]int
	budget := 4*(len(base)+len(current)) + len(trace)
	for distance := range min(maxMyersDistance, len(base)+len(current)) + 1 {
		row := myersRow(trace[:], distance)
		for deletions := range row {
			x := myersStart(trace[:], distance, deletions)
			y := x - (2*deletions - distance)
			for x < len(base) && y < len(current) {
				budget--
				if budget < 0 {
					return false
				}
				if base[x] != current[y] {
					break
				}
				x++
				y++
			}
			row[deletions] = x
			if x == len(base) && y == len(current) {
				d.addMyersPath(s, trace[:], distance)
				return true
			}
		}
	}
	return false
}

func myersRow(trace []int, distance int) []int {
	start := distance * (distance + 1) / 2
	return trace[start : start+distance+1]
}

func myersStart(trace []int, distance, deletions int) int {
	if distance == 0 {
		return 0
	}
	previous := myersRow(trace, distance-1)
	if myersDeleted(previous, deletions) {
		return previous[deletions-1] + 1
	}
	return previous[deletions]
}

func myersDeleted(previous []int, deletions int) bool {
	return deletions > 0 && (deletions == len(previous) || previous[deletions-1] >= previous[deletions])
}

func (d *lineDiff) addMyersPath(s lineSpan, trace []int, distance int) {
	var edits [maxMyersDistance]lineSpan
	deletions := ((s.baseEnd - s.baseStart) - (s.currentEnd - s.currentStart) + distance) / 2
	for step := distance; step > 0; step-- {
		previous := myersRow(trace, step-1)
		deleted := myersDeleted(previous, deletions)
		if deleted {
			deletions--
		}
		x := s.baseStart + previous[deletions]
		y := s.currentStart + previous[deletions] - (2*deletions - (step - 1))
		edit := lineSpan{baseStart: x, baseEnd: x, currentStart: y, currentEnd: y}
		if deleted {
			edit.baseEnd++
		} else {
			edit.currentEnd++
		}
		edits[step-1] = edit
	}
	for _, edit := range edits[:distance] {
		d.add(edit)
	}
}

func (d *lineDiff) patience(s lineSpan) {
	anchors := patienceAnchors(d.base[s.baseStart:s.baseEnd], d.current[s.currentStart:s.currentEnd])
	if len(anchors) == 0 {
		d.addDense(s)
		return
	}

	gap := s
	for _, anchor := range anchors {
		gap.baseEnd = s.baseStart + anchor.base
		gap.currentEnd = s.currentStart + anchor.current
		d.addGap(gap)
		gap.baseStart, gap.currentStart = gap.baseEnd+1, gap.currentEnd+1
	}
	gap.baseEnd, gap.currentEnd = s.baseEnd, s.currentEnd
	d.addGap(gap)
}

func (d *lineDiff) addGap(s lineSpan) {
	s = d.trim(s)
	if s.oneSideEmpty() || !d.myers(s) {
		d.addDense(s)
	}
}

func (d *lineDiff) addDense(s lineSpan) {
	if s.baseEnd-s.baseStart != s.currentEnd-s.currentStart {
		// ponytail: coalesce dense unequal gaps without unique anchors. A
		// repeat-aware anchor pass can refine them if needed.
		d.add(s)
		return
	}

	start := s
	for offset := range s.baseEnd - s.baseStart {
		base, current := s.baseStart+offset, s.currentStart+offset
		if d.base[base] == d.current[current] {
			start.baseEnd, start.currentEnd = base, current
			d.add(start)
			start.baseStart, start.currentStart = base+1, current+1
		}
	}
	start.baseEnd, start.currentEnd = s.baseEnd, s.currentEnd
	d.add(start)
}

type lineAnchor struct {
	base, current int
}

func patienceAnchors(base, current []string) []lineAnchor {
	positions := make(map[string]lineAnchor, len(base))
	for i, line := range base {
		if _, exists := positions[line]; exists {
			positions[line] = lineAnchor{base: -1, current: -1}
		} else {
			positions[line] = lineAnchor{base: i, current: -1}
		}
	}
	for i, line := range current {
		position, exists := positions[line]
		if !exists || position.base < 0 {
			continue
		}
		if position.current >= 0 {
			position.base = -1
		}
		position.current = i
		positions[line] = position
	}

	candidates := make([]lineAnchor, 0, len(positions))
	for i, line := range base {
		if position := positions[line]; position.base == i && position.current >= 0 {
			candidates = append(candidates, position)
		}
	}
	return increasingAnchors(candidates)
}

func increasingAnchors(candidates []lineAnchor) []lineAnchor {
	tails := make([]int, 0, len(candidates))
	previous := make([]int, len(candidates))
	for i, anchor := range candidates {
		index := len(tails)
		if index > 0 && candidates[tails[index-1]].current > anchor.current {
			index = sort.Search(index, func(j int) bool {
				return candidates[tails[j]].current >= anchor.current
			})
		}
		previous[i] = -1
		if index > 0 {
			previous[i] = tails[index-1]
		}
		if index == len(tails) {
			tails = append(tails, i)
		} else {
			tails[index] = i
		}
	}
	if len(tails) == len(candidates) {
		return candidates
	}
	anchors := make([]lineAnchor, len(tails))
	candidate := tails[len(tails)-1]
	for i := len(anchors) - 1; i >= 0; i-- {
		anchors[i] = candidates[candidate]
		candidate = previous[candidate]
	}
	return anchors
}
