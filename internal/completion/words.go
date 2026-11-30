package completion

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Words indexes word occurrences across documents. Its zero value is ready
// to use, and its methods are safe for concurrent use.
type Words struct {
	mu     sync.RWMutex
	docs   map[string]map[string]int
	totals map[string]int
}

// NewWords returns an empty word index.
func NewWords() *Words {
	return &Words{}
}

// Update replaces the indexed words for doc with those from text.
func (w *Words) Update(doc, text string) {
	counts := countWords(text)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.remove(doc)
	if len(counts) == 0 {
		return
	}
	if w.docs == nil {
		w.docs = make(map[string]map[string]int)
		w.totals = make(map[string]int)
	}
	w.docs[doc] = counts
	for word, count := range counts {
		w.totals[word] += count
	}
}

// Remove discards the indexed words for doc.
func (w *Words) Remove(doc string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.remove(doc)
}

func (w *Words) remove(doc string) {
	for word, count := range w.docs[doc] {
		remaining := w.totals[word] - count
		if remaining == 0 {
			delete(w.totals, word)
		} else {
			w.totals[word] = remaining
		}
	}
	delete(w.docs, doc)
}

func countWords(text string) map[string]int {
	counts := make(map[string]int)
	for word := range strings.FieldsFuncSeq(text, func(r rune) bool {
		return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if utf8.RuneCountInString(word) < 3 {
			continue
		}
		for _, r := range word {
			if r != '_' && !unicode.IsLetter(r) {
				continue
			}
			if _, exists := counts[word]; !exists {
				word = strings.Clone(word)
			}
			counts[word]++
			break
		}
	}
	return counts
}

type wordMatch struct {
	word    string
	count   int
	quality int
}

// Suggest returns up to n case-insensitive prefix matches by decreasing frequency.
// It skips the exact exclude word. Ties favor matching case, then lexical order.
func (w *Words) Suggest(prefix string, n int, exclude string) []string {
	if n <= 0 {
		return nil
	}
	w.mu.RLock()
	matches := w.matchWords(prefix, n, exclude)
	w.mu.RUnlock()
	slices.SortFunc(matches, compareWords)
	words := make([]string, min(n, len(matches)))
	for i := range words {
		words[i] = matches[i].word
	}
	return words
}

func (w *Words) matchWords(prefix string, n int, exclude string) []wordMatch {
	capacity := len(w.totals)
	bounded := n < capacity/2
	if bounded {
		capacity = 2 * n
	}
	matches := make([]wordMatch, 0, capacity)
	var cutoff wordMatch
	// ponytail: scan word totals once per query. Add a prefix index if a
	// larger vocabulary makes this scan too slow.
	for word, count := range w.totals {
		if word == exclude || count < cutoff.count {
			continue
		}
		quality := prefixQuality(word, prefix)
		if quality == 0 {
			continue
		}
		candidate := wordMatch{word: word, count: count, quality: quality}
		if cutoff.word != "" && compareWords(candidate, cutoff) >= 0 {
			continue
		}
		matches = append(matches, candidate)
		if bounded && len(matches) == capacity {
			slices.SortFunc(matches, compareWords)
			matches = matches[:n]
			cutoff = matches[n-1]
		}
	}
	return matches
}

func compareWords(a, b wordMatch) int {
	if frequency := cmp.Compare(b.count, a.count); frequency != 0 {
		return frequency
	}
	if quality := cmp.Compare(b.quality, a.quality); quality != 0 {
		return quality
	}
	return strings.Compare(a.word, b.word)
}
