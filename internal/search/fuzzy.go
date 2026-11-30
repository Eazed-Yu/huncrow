package search

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	basenameScore  = 1_000_000
	maxRecentBonus = 512
)

// Find ranks file paths matching a case-insensitive subsequence. A positive
// limit caps the result count; a nonpositive limit returns all matches.
func (ix *Index) Find(pattern string, limit int) []FileMatch {
	query := []rune(pattern)
	for i, r := range query {
		query[i] = foldRune(r)
	}
	positions := make([]int, len(query))
	ix.mu.RLock()
	matches := ix.findMatches(query, positions, limit)
	ix.mu.RUnlock()

	if len(query) > 0 {
		for i := range matches {
			match := &matches[i]
			start := 0
			if match.Score >= basenameScore {
				start = strings.LastIndexByte(match.Path, '/') + 1
			}
			fuzzyPositions(match.Path[start:], query, positions)
			match.Positions = slices.Clone(positions)
			for j := range match.Positions {
				match.Positions[j] += start
			}
		}
	}
	return matches
}

func (ix *Index) findMatches(query []rune, positions []int, limit int) []FileMatch {
	capacity := len(ix.files)
	bounded := limit > 0 && limit < capacity/2
	if bounded {
		capacity = 2 * limit
	}
	matches := make([]FileMatch, 0, capacity)
	for name, start := range ix.files {
		score := ix.recent[name]
		if len(query) > 0 {
			rank, ok := fuzzyFileScore(name, start, query, positions)
			if !ok {
				continue
			}
			score = rank + 8*min(score, maxRecentBonus/8)
		}
		matches = append(matches, FileMatch{Path: name, Score: score})
		if bounded && len(matches) == capacity {
			slices.SortFunc(matches, compareFileMatches)
			matches = matches[:limit]
		}
	}
	slices.SortFunc(matches, compareFileMatches)
	if limit > 0 && limit < len(matches) {
		matches = matches[:limit]
	}
	return matches
}

func compareFileMatches(a, b FileMatch) int {
	if byScore := cmp.Compare(b.Score, a.Score); byScore != 0 {
		return byScore
	}
	return strings.Compare(a.Path, b.Path)
}

func fuzzyFileScore(name string, start int, query []rune, positions []int) (int, bool) {
	score := 512 - min(len(name), 512)
	if fuzzyPositions(name[start:], query, positions) {
		return basenameScore + score + matchBonus(name[start:], positions), true
	}
	if start == 0 || !fuzzyPositions(name, query, positions) {
		return 0, false
	}
	// Leave enough space for the recency bonus below the basename score.
	return min(score+matchBonus(name, positions), basenameScore-maxRecentBonus-1), true
}

func fuzzyPositions(text string, query []rune, positions []int) bool {
	if len(text) < len(query) {
		return false
	}
	next := 0
	for i, r := range text {
		if foldRune(r) != query[next] {
			continue
		}
		positions[next] = i
		next++
		if next == len(query) {
			// Tighten this match from its end to avoid highlighting a
			// distant prefix when a closer occurrence fits.
			if i-positions[0] != len(query)-1 {
				tightenMatch(text[:i], query[:next-1], positions)
			}
			return true
		}
	}
	return false
}

func tightenMatch(prefix string, query []rune, positions []int) {
	for i, at := len(query)-1, len(prefix); i >= 0; {
		r, size := utf8.DecodeLastRuneInString(prefix[:at])
		at -= size
		if foldRune(r) == query[i] {
			positions[i] = at
			i--
		}
	}
}

func matchBonus(text string, positions []int) int {
	const consecutive = 144
	const wordStart = 96
	score, previous := 0, -1
	for _, at := range positions {
		if at == 0 {
			score += wordStart
		} else {
			r, size := utf8.DecodeLastRuneInString(text[:at])
			if at-size == previous {
				score += consecutive
			}
			if isWordStart(r, text[at:]) {
				score += wordStart
			}
		}
		previous = at
	}
	return score
}

func isWordStart(previous rune, suffix string) bool {
	switch previous {
	case '/', '_', '-', '.':
		return true
	}
	next, _ := utf8.DecodeRuneInString(suffix)
	return unicode.IsUpper(next) && (unicode.IsLower(previous) || unicode.IsDigit(previous))
}

func foldRune(r rune) rune {
	if r >= utf8.RuneSelf {
		r = foldUnicode(r)
	}
	if r >= 'A' && r <= 'Z' {
		r += 'a' - 'A'
	}
	return r
}

func foldUnicode(r rune) rune {
	lowest := r
	for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
		lowest = min(lowest, next)
	}
	return lowest
}
