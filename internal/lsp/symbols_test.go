package lsp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type symbolFixture struct {
	Name      string          `json:"name"`
	Detail    string          `json:"detail,omitempty"`
	Kind      int             `json:"kind"`
	Range     protocolRange   `json:"range"`
	Selection protocolRange   `json:"selectionRange"`
	Children  []symbolFixture `json:"children,omitempty"`
}

func symbolOnFirstLine(name string, start, end int) symbolFixture {
	span := protocolRange{Start: Position{Character: start}, End: Position{Character: end}}
	return symbolFixture{Name: name, Kind: 12, Range: span, Selection: span}
}

type symbolLocationFixture struct {
	URI   string        `json:"uri"`
	Range protocolRange `json:"range"`
}

type flatSymbolFixture struct {
	Name          string                `json:"name"`
	Kind          int                   `json:"kind"`
	Location      symbolLocationFixture `json:"location"`
	ContainerName string                `json:"containerName"`
}

func (s symbolFixture) flat(uri string) flatSymbolFixture {
	return flatSymbolFixture{Name: s.Name, Kind: s.Kind, Location: symbolLocationFixture{uri, s.Range}, ContainerName: "unrelated"}
}

func encodeSymbolFixture(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestManagerDocumentSymbolsHierarchy(t *testing.T) {
	root := t.TempDir()
	name := "source # 中.go"
	const text = "a中😀x尾 次"
	parent := symbolOnFirstLine("中😀", 0, 6)
	parent.Detail = "source"
	parent.Kind = 5
	parent.Selection = symbolOnFirstLine("", 1, 4).Range
	last := symbolOnFirstLine("尾", 2, 6)
	last.Selection = symbolOnFirstLine("", 5, 6).Range
	parent.Children = []symbolFixture{last, symbolOnFirstLine("x", 4, 5)}
	m, transcript := fakeManager(t, root, fakeConfig{
		Capabilities:    json.RawMessage(`{"documentSymbolProvider":true,"positionEncoding":"utf-16"}`),
		DocumentSymbols: encodeSymbolFixture(t, []symbolFixture{symbolOnFirstLine("次", 7, 8), parent}),
	})
	m.Open(filepath.Join(root, name), "go", 1, text)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, snapshot, err := m.DocumentSymbols(ctx, name)
	want := []DocumentSymbol{
		{Name: "中😀", Detail: "source", Kind: 5, Range: Range{0, 12}, Selection: Range{1, 8}, Children: []DocumentSymbol{
			{Name: "x", Kind: 12, Range: Range{8, 9}, Selection: Range{8, 9}},
			{Name: "尾", Kind: 12, Range: Range{4, 12}, Selection: Range{9, 12}},
		}},
		{Name: "次", Kind: 12, Range: Range{13, 16}, Selection: Range{13, 16}},
	}
	if err != nil || snapshot != text || !reflect.DeepEqual(got, want) {
		t.Fatalf("DocumentSymbols = %+v, %q, %v, want %+v, %q, nil", got, snapshot, err, want, text)
	}
	verifyDocumentSymbolWire(t, transcript, filepath.Join(root, name))
}

func TestManagerDocumentSymbolsFlat(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "doc # 中.go")
	uri := fileURI(path)
	item := func(name string, start, end int) flatSymbolFixture {
		return symbolOnFirstLine(name, start, end).flat(uri)
	}
	child := item("child", 1, 9)
	child.Location.URI = strings.Replace(uri, "/doc", "/%64oc", 1)
	foreign := item("foreign", 5, 7)
	foreign.Location.URI = fileURI(filepath.Join(root, "foreign.go"))
	response := []flatSymbolFixture{
		item("equal-a", 30, 35), item("right-overlap", 21, 29), item("leaf", 3, 4), foreign,
		item("ambiguous", 22, 23), item("only-left", 16, 19), child, item("equal-b", 30, 35),
		item("left-overlap", 15, 24), item("parent", 0, 14), item("equal-child", 31, 32),
	}
	m, _ := fakeManager(t, root, fakeConfig{
		Capabilities:    json.RawMessage(`{"documentSymbolProvider":true}`),
		DocumentSymbols: encodeSymbolFixture(t, response),
	})
	const text = "0123456789abcdefghijklmnopqrstuvwxyz"
	m.Open(path, "go", 1, text)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, snapshot, err := m.DocumentSymbols(ctx, path)
	if err != nil || snapshot != text {
		t.Fatalf("DocumentSymbols snapshot = %q, %v, want %q, nil", snapshot, err, text)
	}
	verifyFlatSymbolTree(t, got)
}

func verifyFlatSymbolTree(t *testing.T, got []DocumentSymbol) {
	t.Helper()
	symbol := func(name string, start, end int) DocumentSymbol {
		span := Range{start, end}
		return DocumentSymbol{Name: name, Kind: 12, Range: span, Selection: span}
	}
	child := symbol("child", 1, 9)
	child.Children = []DocumentSymbol{symbol("leaf", 3, 4)}
	parent := symbol("parent", 0, 14)
	parent.Children = []DocumentSymbol{child}
	left := symbol("left-overlap", 15, 24)
	left.Children = []DocumentSymbol{symbol("only-left", 16, 19)}
	want := []DocumentSymbol{parent, left, symbol("right-overlap", 21, 29), symbol("ambiguous", 22, 23)}
	if len(got) != 7 || !reflect.DeepEqual(got[:4], want) {
		t.Fatalf("flat tree = %+v, want %+v followed by the equal ranges and their ambiguous child", got, want)
	}
	equalA, equalB := symbol("equal-a", 30, 35), symbol("equal-b", 30, 35)
	if got[4].Name == equalB.Name {
		equalA, equalB = equalB, equalA
	}
	if want := []DocumentSymbol{equalA, equalB, symbol("equal-child", 31, 32)}; !reflect.DeepEqual(got[4:], want) {
		t.Fatalf("equal ranges and their ambiguous child = %+v, want %+v", got[4:], want)
	}
}

func TestDecodeDocumentSymbolsNormalizes(t *testing.T) {
	const text = "a中😀z\n尾"
	widened := symbolOnFirstLine("甲\r\n乙\n丙\r丁", 2, 4)
	widened.Kind = 27
	widened.Selection = protocolRange{
		Start: Position{Line: -99, Character: -99},
		End:   Position{Line: 99, Character: 99},
	}
	blank := symbolOnFirstLine("", 0, 6)
	blank.Children = []symbolFixture{widened}
	const runeLimit = 200
	longName := strings.Repeat("界", runeLimit)
	truncated := symbolOnFirstLine(longName+"😀", 4, 99)
	truncated.Kind = 26
	last := symbolFixture{
		Name:      "尾",
		Kind:      -1,
		Range:     protocolRange{Start: Position{Line: 1}, End: Position{Line: 1, Character: 1}},
		Selection: protocolRange{Start: Position{Line: 1}, End: Position{Line: 1, Character: 1}},
	}
	raw := encodeSymbolFixture(t, []symbolFixture{last, truncated, blank})
	got, err := decodeDocumentSymbols(t.Context(), raw, "", text, PositionUTF16)
	want := []DocumentSymbol{
		{Name: "甲 乙 丙 丁", Range: Range{0, len(text)}, Selection: Range{0, len(text)}},
		{Name: longName, Kind: 26, Range: Range{8, 9}, Selection: Range{8, 9}},
		{Name: "尾", Range: Range{10, 13}, Selection: Range{10, 13}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded symbols = %+v, %v, want %+v", got, err, want)
	}
}

func TestDecodeDocumentSymbolsDepthLimit(t *testing.T) {
	const depthLimit = 64
	branch := nestedSymbolFixture(symbolOnFirstLine("branch", 0, 1), depthLimit+6)
	branch.Name = "root"
	raw := encodeSymbolFixture(t, []symbolFixture{branch, symbolOnFirstLine("sibling", 1, 2)})
	got, err := decodeDocumentSymbols(t.Context(), raw, "", "ab", PositionUTF16)
	verifySymbolDepth(t, got, err, depthLimit)
}

func TestDecodeDocumentSymbolsFlatDepthLimit(t *testing.T) {
	const depthLimit = 64
	const extent = 2 * (depthLimit + 6)
	path := filepath.Join(t.TempDir(), "main.go")
	uri := fileURI(path)
	tests := []struct {
		name                     string
		flatDepth, childrenDepth int
	}{
		{"flat", 70, 0},
		{"flat with explicit children", 60, 10},
	}
	type flatBranchFixture struct {
		flatSymbolFixture
		Children []symbolFixture `json:"children,omitempty"`
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			items := []flatBranchFixture{{flatSymbolFixture: symbolOnFirstLine("sibling", extent, extent+1).flat(uri)}}
			for start := tc.flatDepth - 1; start > 0; start-- {
				symbol := symbolOnFirstLine("branch", start, extent-start)
				record := flatBranchFixture{flatSymbolFixture: symbol.flat(uri)}
				if start == tc.flatDepth-1 && tc.childrenDepth != 0 {
					record.Children = []symbolFixture{nestedSymbolFixture(symbol, tc.childrenDepth)}
				}
				items = append(items, record)
			}
			items = append(items, flatBranchFixture{flatSymbolFixture: symbolOnFirstLine("root", 0, extent).flat(uri)})
			raw := encodeSymbolFixture(t, items)
			got, err := decodeDocumentSymbols(t.Context(), raw, path, strings.Repeat("x", extent+1), PositionUTF16)
			verifySymbolDepth(t, got, err, depthLimit)
		})
	}
}

func nestedSymbolFixture(node symbolFixture, depth int) symbolFixture {
	branch := node
	for range depth - 1 {
		parent := node
		parent.Children = []symbolFixture{branch}
		branch = parent
	}
	return branch
}

func verifySymbolDepth(t *testing.T, got []DocumentSymbol, err error, depthLimit int) {
	t.Helper()
	if err != nil || len(got) != 2 || got[0].Name != "root" || got[1].Name != "sibling" {
		t.Fatalf("decoded roots = %d, %v, want limited branch and sibling", len(got), err)
	}
	depth := 1
	for node := got[0]; len(node.Children) != 0; node = node.Children[0] {
		if len(node.Children) != 1 {
			t.Fatalf("depth %d has %d children, want 1", depth, len(node.Children))
		}
		depth++
	}
	if depth != depthLimit {
		t.Fatalf("retained depth = %d, want %d", depth, depthLimit)
	}
}

func TestDecodeDocumentSymbolsNodeLimit(t *testing.T) {
	const nodeLimit = 10_000
	const childrenPerRoot = 6_000
	roots := []symbolFixture{symbolOnFirstLine("first", 0, 1), symbolOnFirstLine("second", 1, 2)}
	for i := range roots {
		roots[i].Children = make([]symbolFixture, childrenPerRoot)
		for j := range roots[i].Children {
			roots[i].Children[j] = symbolOnFirstLine("child", i, i+1)
		}
	}
	raw := encodeSymbolFixture(t, roots)
	got, err := decodeDocumentSymbols(t.Context(), raw, "", "ab", PositionUTF16)
	if err != nil || len(got) != 2 {
		t.Fatalf("decoded roots = %d, %v, want 2", len(got), err)
	}
	first, second := len(got[0].Children), len(got[1].Children)
	if first > childrenPerRoot || second > childrenPerRoot || first+second+len(got) != nodeLimit {
		t.Fatalf("decoded node counts = 2 roots and children %d + %d, want %d total", first, second, nodeLimit)
	}
}
