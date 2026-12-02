package outline

import (
	"slices"
	"testing"
)

func TestKindValues(t *testing.T) {
	kinds := [...]Kind{
		KindUnknown, KindFile, KindModule, KindNamespace, KindPackage, KindClass,
		KindMethod, KindProperty, KindField, KindConstructor, KindEnum, KindInterface,
		KindFunction, KindVariable, KindConstant, KindString, KindNumber, KindBoolean,
		KindArray, KindObject, KindKey, KindNull, KindEnumMember, KindStruct,
		KindEvent, KindOperator, KindTypeParameter,
	}
	for want, kind := range kinds {
		if int(kind) != want {
			t.Errorf("kind at index %d = %d, want %d", want, kind, want)
		}
	}
	if KindHeading != 100 {
		t.Errorf("KindHeading = %d, want 100", KindHeading)
	}
}

func TestEnclosing(t *testing.T) {
	branch := Symbol{Range: Range{10, 20}, Children: []Symbol{{Range: Range{15, 18}}}}
	tail := Symbol{Range: Range{42, 50}, Children: []Symbol{{Range: Range{44, 50}}}}
	symbols := []Symbol{
		{Range: Range{5, 30}, Children: []Symbol{branch, {Range: Range{20, 22}}}},
		{Range: Range{32, 50}, Children: []Symbol{tail}},
		{Range: Range{45, 48}},
	}
	for _, tc := range []struct {
		name   string
		offset int
		want   []int
	}{
		{"before first symbol", 4, nil},
		{"root start", 5, []int{0}},
		{"deep symbol start", 15, []int{0, 0, 0}},
		{"deep symbol end", 18, []int{0, 0}},
		{"next sibling start", 20, []int{0, 1}},
		{"sibling end", 22, []int{0}},
		{"gap between roots", 30, nil},
		{"overlapping roots", 46, []int{1, 0, 0}},
		{"end of document", 50, []int{1, 0, 0}},
		{"past end", 51, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Enclosing(symbols, tc.offset)
			if !slices.Equal(got, tc.want) || tc.want == nil && got != nil {
				t.Fatalf("Enclosing(%d) = %v, want %v", tc.offset, got, tc.want)
			}
		})
	}
	if got := Enclosing(nil, 0); got != nil {
		t.Errorf("Enclosing(nil, 0) = %v, want nil", got)
	}
}

func TestEnclosingEndPicksLast(t *testing.T) {
	first := Symbol{Range: Range{1, 10}, Children: []Symbol{{Range: Range{2, 10}}}}
	symbols := []Symbol{first, {Range: Range{5, 10}}}
	if got := Enclosing(symbols, 10); !slices.Equal(got, []int{1}) {
		t.Errorf("Enclosing at EOF = %v, want [1]", got)
	}
}

func TestFlatten(t *testing.T) {
	child := Symbol{Name: "child", Children: []Symbol{{Name: "grandchild"}}}
	symbols := []Symbol{
		{Name: "root", Children: []Symbol{child, {Name: "sibling"}}},
		{Name: "next root"},
	}
	want := []Item{
		{Symbol: &symbols[0], Depth: 0},
		{Symbol: &symbols[0].Children[0], Depth: 1},
		{Symbol: &symbols[0].Children[0].Children[0], Depth: 2},
		{Symbol: &symbols[0].Children[1], Depth: 1},
		{Symbol: &symbols[1], Depth: 0},
	}
	got := Flatten(symbols)
	if len(got) != len(want) {
		t.Fatalf("Flatten returned %d items, want %d", len(got), len(want))
	}
	for i, item := range got {
		if item != want[i] {
			t.Errorf("Flatten item %d = {%p, %d}, want {%p, %d}", i, item.Symbol, item.Depth, want[i].Symbol, want[i].Depth)
		}
	}
}
