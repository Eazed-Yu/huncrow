package outline

import (
	"sort"

	"github.com/Licoy/huncrow/internal/lsp"
)

// FromLSP converts a language server's document symbols into a tree whose
// offsets refer to text, the snapshot DocumentSymbols returned with them.
func FromLSP(symbols []lsp.DocumentSymbol, text string) []Symbol {
	lines := lineStarts(text)
	var convert func([]lsp.DocumentSymbol) []Symbol
	convert = func(level []lsp.DocumentSymbol) []Symbol {
		if len(level) == 0 {
			return nil
		}
		out := make([]Symbol, 0, len(level))
		for _, s := range level {
			kind := KindUnknown
			if s.Kind >= 1 && s.Kind <= 26 {
				kind = Kind(s.Kind)
			}
			start := min(max(s.Selection.Start, 0), len(text))
			out = append(out, Symbol{
				Name:     s.Name,
				Detail:   s.Detail,
				Kind:     kind,
				Range:    Range{Start: s.Range.Start, End: s.Range.End},
				Select:   Range{Start: s.Selection.Start, End: s.Selection.End},
				Line:     sort.SearchInts(lines, start+1),
				Children: convert(s.Children),
			})
		}
		return out
	}
	return convert(symbols)
}

// lineStarts returns the byte offset of each line's start; LF, CRLF and a
// lone CR end lines, as in LSP.
func lineStarts(text string) []int {
	starts := []int{0}
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\n':
			starts = append(starts, i+1)
		case '\r':
			if i+1 < len(text) && text[i+1] == '\n' {
				i++
			}
			starts = append(starts, i+1)
		}
	}
	return starts
}
