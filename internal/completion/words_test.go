package completion

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestWordsUpdateAndRemove(t *testing.T) {
	var words Words
	checkSuggestions(t, &words, "", 10, "", nil)
	words.Update("first", "alpha alpha alpine ALPHA")
	words.Update("second", "alpha alpine alpine")
	checkSuggestions(t, &words, "al", 10, "", []string{"alpha", "alpine", "ALPHA"})
	checkSuggestions(t, &words, "al", 1, "alpha", []string{"alpine"})
	checkSuggestions(t, &words, "al", 3, "ALPHA", []string{"alpha", "alpine"})
	checkSuggestions(t, &words, "aln", 10, "", nil)
	checkSuggestions(t, &words, "al", 0, "", nil)
	checkSuggestions(t, &words, "al", -1, "", nil)

	words.Update("first", "algebra ALPHA ALPHA")
	checkSuggestions(t, &words, "al", 10, "", []string{"alpine", "ALPHA", "algebra", "alpha"})
	checkSuggestions(t, &words, "AL", 10, "", []string{"ALPHA", "alpine", "algebra", "alpha"})
	words.Remove("second")
	words.Remove("missing")
	checkSuggestions(t, &words, "al", 10, "", []string{"ALPHA", "algebra"})
	words.Update("first", "")
	checkSuggestions(t, &words, "al", 10, "", nil)
}

func TestWordsUnicode(t *testing.T) {
	words := NewWords()
	words.Update("doc", "élan 你好界 你好 １２３ ١٢٣ 42 7mix ab_ __ __9 ___ 2a résumé co-op Key ſea")
	checkSuggestions(t, words, "", 20, "", []string{"7mix", "__9", "___", "ab_", "résumé", "élan", "ſea", "Key", "你好界"})
	checkSuggestions(t, words, "ÉL", 10, "", []string{"élan"})
	checkSuggestions(t, words, "ke", 10, "", []string{"Key"})
	checkSuggestions(t, words, "Se", 10, "sea", []string{"ſea"})
	checkSuggestions(t, words, "你好", 10, "", []string{"你好界"})
}

func TestWordsBoundedSuggest(t *testing.T) {
	words := NewWords()
	var text strings.Builder
	for i := range 200 {
		word := fmt.Sprintf("entry_%03d ", i)
		text.WriteString(strings.Repeat(word, 1+i%3))
	}
	text.WriteString("ENTRY_000 ENTRY_000 ENTRY_000")
	words.Update("doc", text.String())
	want := []string{"entry_005", "entry_008", "entry_011", "entry_014", "entry_017"}
	for range 20 {
		checkSuggestions(t, words, "entry_", 5, "entry_002", want)
	}
}

func TestWordsConcurrent(t *testing.T) {
	words := NewWords()
	var workers sync.WaitGroup
	for i := range 8 {
		workers.Go(func() {
			doc := fmt.Sprintf("doc-%d", i)
			for range 100 {
				words.Update(doc, "shared shared temporary")
				if got := words.Suggest("sh", 1, ""); !slices.Equal(got, []string{"shared"}) {
					t.Errorf("Suggest during update = %v", got)
				}
				words.Remove(doc)
			}
		})
	}
	workers.Wait()
	checkSuggestions(t, words, "", 10, "", nil)
}

func checkSuggestions(t *testing.T, words *Words, prefix string, n int, exclude string, want []string) {
	t.Helper()
	if got := words.Suggest(prefix, n, exclude); !slices.Equal(got, want) {
		t.Fatalf("Suggest(%q, %d, %q) = %v, want %v", prefix, n, exclude, got, want)
	}
}

func BenchmarkWordsSuggest(b *testing.B) {
	words := NewWords()
	for doc := range 100 {
		var text strings.Builder
		for i := range 1000 {
			fmt.Fprintf(&text, "identifier_%05d ", doc*1000+i)
		}
		words.Update(fmt.Sprintf("doc-%d", doc), text.String())
	}
	for _, tt := range []struct {
		name   string
		prefix string
		first  string
	}{
		{"Selective", "identifier_042", "identifier_04200"},
		{"Broad", "identifier_", "identifier_00000"},
		{"Folded", "IDENTIFIER_", "identifier_00000"},
		{"Empty", "", "identifier_00000"},
	} {
		b.Run(tt.name, func(b *testing.B) {
			b.ReportAllocs()
			const limit = 50
			for b.Loop() {
				if got := words.Suggest(tt.prefix, limit, ""); len(got) != limit || got[0] != tt.first {
					b.Fatalf("Suggest returned %v, want %d results starting at %q", got, limit, tt.first)
				}
			}
		})
	}
}
