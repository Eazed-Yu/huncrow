// Package outline models a document's structure and provides read-only queries
// for symbol trees. Each Markdown call returns its own tree. Shared trees can
// be read concurrently. Confine mutations to one goroutine and synchronize
// them with readers, including readers of pointers returned by Flatten.
package outline

// Kind identifies a symbol's kind. Values 1 through 26 match LSP SymbolKind.
type Kind uint8

const (
	KindUnknown       Kind = 0
	KindFile          Kind = 1
	KindModule        Kind = 2
	KindNamespace     Kind = 3
	KindPackage       Kind = 4
	KindClass         Kind = 5
	KindMethod        Kind = 6
	KindProperty      Kind = 7
	KindField         Kind = 8
	KindConstructor   Kind = 9
	KindEnum          Kind = 10
	KindInterface     Kind = 11
	KindFunction      Kind = 12
	KindVariable      Kind = 13
	KindConstant      Kind = 14
	KindString        Kind = 15
	KindNumber        Kind = 16
	KindBoolean       Kind = 17
	KindArray         Kind = 18
	KindObject        Kind = 19
	KindKey           Kind = 20
	KindNull          Kind = 21
	KindEnumMember    Kind = 22
	KindStruct        Kind = 23
	KindEvent         Kind = 24
	KindOperator      Kind = 25
	KindTypeParameter Kind = 26

	KindHeading Kind = 100 // A Markdown heading.
)

// Range is a byte range [Start, End) in the source document.
type Range struct{ Start, End int }

// Symbol is a node in a document's structure. See the package documentation
// for rules on sharing and mutating nodes.
type Symbol struct {
	Name     string // Nonempty, single-line display text.
	Detail   string // Optional detail, such as a signature.
	Kind     Kind
	Level    int    // Heading level 1–6, or zero for other symbols.
	Range    Range  // Whole extent, such as a heading's section.
	Select   Range  // Name range and jump target.
	Line     int    // One-based line of Select.Start.
	Anchor   string // Deduplicated heading slug, or empty for other symbols.
	Children []Symbol
}

// Enclosing returns the index path to the deepest symbol whose range contains
// offset, or nil. When paths are equally deep, the later one in tree order wins.
// The largest root Range.End acts as EOF. There, the path follows the last
// symbol at each level that ends at offset.
func Enclosing(symbols []Symbol, offset int) []int {
	end := 0
	for i := range symbols {
		end = max(end, symbols[i].Range.End)
	}
	if offset > end {
		return nil
	}
	atEnd := offset == end
	var best []int
	var walk func([]Symbol, []int)
	walk = func(level []Symbol, path []int) {
		for i := len(level) - 1; i >= 0; i-- {
			symbol := &level[i]
			r := symbol.Range
			if offset < r.Start || offset > r.End || atEnd != (offset == r.End) {
				continue
			}
			next := append(path, i)
			walk(symbol.Children, next)
			if len(next) > len(best) {
				best = append(best[:0], next...)
			}
			if atEnd {
				return
			}
		}
	}
	walk(symbols, nil)
	return best
}

// Item is a symbol in document order with its depth (roots are zero).
type Item struct {
	Symbol *Symbol // Points into the tree passed to Flatten.
	Depth  int
}

// Flatten lists symbols depth-first, visiting siblings in the given order.
func Flatten(symbols []Symbol) []Item {
	var items []Item
	var walk func([]Symbol, int)
	walk = func(level []Symbol, depth int) {
		for i := range level {
			symbol := &level[i]
			items = append(items, Item{Symbol: symbol, Depth: depth})
			walk(symbol.Children, depth+1)
		}
	}
	walk(symbols, 0)
	return items
}
