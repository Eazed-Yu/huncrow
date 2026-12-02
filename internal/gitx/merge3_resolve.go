package gitx

import "strings"

// Merge3Result holds aligned chunks and resolutions. Each unresolved conflict
// has a nil resolution. Treat the slices as immutable while sharing a result.
type Merge3Result struct {
	Chunks   []Chunk
	Resolved [][]byte
}

// ResolveSimple applies non-conflicting chunks and resolves conflicts when they
// differ only in trailing spaces or tabs, one contains the other's complete
// lines, or both insert distinct lines at the same point. Equivalent whitespace
// changes keep ours, and combined insertions put ours first.
func ResolveSimple(base, ours, theirs []byte) Merge3Result {
	baseLines, oursLines, theirsLines := mergeLines(base), mergeLines(ours), mergeLines(theirs)
	chunks := merge3Lines(baseLines, oursLines, theirsLines)
	resolved := make([][]byte, len(chunks))
	for i, chunk := range chunks {
		oursPart := oursLines[chunk.OursStart:chunk.OursEnd]
		theirsPart := theirsLines[chunk.TheirsStart:chunk.TheirsEnd]
		switch chunk.Kind {
		case ChunkTheirs:
			resolved[i] = []byte(strings.Join(theirsPart, ""))
		case ChunkConflict:
			resolved[i] = resolveMergeConflict(chunk.BaseStart == chunk.BaseEnd, oursPart, theirsPart)
		default:
			resolved[i] = []byte(strings.Join(oursPart, ""))
		}
	}
	return Merge3Result{Chunks: chunks, Resolved: resolved}
}

func resolveMergeConflict(insertion bool, ours, theirs []string) []byte {
	// A deletion and an edit must be reviewed together.
	if len(ours) == 0 || len(theirs) == 0 {
		return nil
	}
	oursText, theirsText := strings.Join(ours, ""), strings.Join(theirs, "")
	switch {
	case equalMergeTrailingSpace(ours, theirs), containsMergeLines(oursText, theirsText):
		return []byte(oursText)
	case containsMergeLines(theirsText, oursText):
		return []byte(theirsText)
	case insertion && !mergeUnterminated(ours) && disjointMergeLines(ours, theirs):
		return []byte(oursText + theirsText)
	default:
		return nil
	}
}

func equalMergeTrailingSpace(ours, theirs []string) bool {
	if len(ours) != len(theirs) {
		return false
	}
	for i, own := range ours {
		other := theirs[i]
		ownEnding, otherEnding := selectionLineEnding(own), selectionLineEnding(other)
		if ownEnding != otherEnding || trimMergeTrailingSpace(own, ownEnding) != trimMergeTrailingSpace(other, otherEnding) {
			return false
		}
	}
	return true
}

func trimMergeTrailingSpace(line, ending string) string {
	return strings.TrimRight(line[:len(line)-len(ending)], " \t")
}

func containsMergeLines(text, subset string) bool {
	if strings.HasSuffix(subset, "\n") {
		return strings.HasPrefix(text, subset) || strings.Contains(text, "\n"+subset)
	}
	start := len(text) - len(subset)
	return strings.HasSuffix(text, subset) && (start == 0 || text[start-1] == '\n')
}

func disjointMergeLines(ours, theirs []string) bool {
	seen := make(map[string]struct{}, len(ours))
	for _, line := range ours {
		seen[trimMergeTrailingSpace(line, selectionLineEnding(line))] = struct{}{}
	}
	for _, line := range theirs {
		if _, exists := seen[trimMergeTrailingSpace(line, selectionLineEnding(line))]; exists {
			return false
		}
	}
	return true
}
