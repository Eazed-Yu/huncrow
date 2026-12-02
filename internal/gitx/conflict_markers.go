package gitx

import (
	"cmp"
	"slices"
	"strings"
)

// MarkerRegion describes a complete conflict and its contents using zero-based,
// half-open line ranges. Without a base section, BaseStart and BaseEnd are -1.
// Copies are independent.
type MarkerRegion struct {
	Start, End             int
	OursStart, OursEnd     int
	BaseStart, BaseEnd     int
	TheirsStart, TheirsEnd int
}

// ConflictMarkers returns complete conflict marker regions in start-line order.
// Each region has an optional diff3 base section.
func ConflictMarkers(text []byte) []MarkerRegion {
	var regions []MarkerRegion
	var open []markerFrame
	for i, line := range splitSelectionLines(string(text)) {
		symbol, width := conflictMarkerLine(line)
		if symbol == '<' {
			open = append(open, markerFrame{width: width, region: MarkerRegion{
				Start: i, OursStart: i + 1, BaseStart: -1, BaseEnd: -1, TheirsStart: -1,
			}})
			continue
		}
		if symbol == 0 || len(open) == 0 || open[len(open)-1].width != width {
			continue
		}
		frame := &open[len(open)-1]
		if frame.accept(symbol, i) {
			if frame.region.TheirsStart >= 0 {
				regions = append(regions, frame.region)
			}
			open = open[:len(open)-1]
		}
	}
	slices.SortFunc(regions, func(a, b MarkerRegion) int { return cmp.Compare(a.Start, b.Start) })
	return regions
}

type markerFrame struct {
	width  int
	region MarkerRegion
}

func (f *markerFrame) accept(symbol byte, line int) (closed bool) {
	r := &f.region
	switch {
	case symbol == '|' && r.BaseStart < 0 && r.TheirsStart < 0:
		r.OursEnd, r.BaseStart = line, line+1
	case symbol == '=' && r.TheirsStart < 0:
		if r.BaseStart >= 0 {
			r.BaseEnd = line
		} else {
			r.OursEnd = line
		}
		r.TheirsStart = line + 1
	case symbol == '>':
		r.TheirsEnd, r.End = line, line+1
		return true
	}
	return false
}

// hasConflictMarkers also detects incomplete regions after manual edits. A
// separator alone can be an ordinary line of text.
func hasConflictMarkers(text []byte) bool {
	for line := range strings.SplitAfterSeq(string(text), "\n") {
		if symbol, _ := conflictMarkerLine(line); symbol != 0 && symbol != '=' {
			return true
		}
	}
	return false
}

func conflictMarkerLine(line string) (symbol byte, width int) {
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if len(line) < 7 || !strings.ContainsRune("<|=>", rune(line[0])) {
		return 0, 0
	}
	symbol = line[0]
	for width = 1; width < len(line) && line[width] == symbol; width++ {
	}
	if width < 7 {
		return 0, 0
	}
	if suffix := line[width:]; suffix != "" {
		if symbol == '=' && strings.Trim(suffix, " \t") != "" {
			return 0, 0
		}
		if suffix[0] != ' ' && suffix[0] != '\t' {
			return 0, 0
		}
	}
	return symbol, width
}
