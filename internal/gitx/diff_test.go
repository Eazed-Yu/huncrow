package gitx

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestLineChanges(t *testing.T) {
	for _, tt := range []struct {
		name, base, current string
		want                []Hunk
	}{
		{name: "same", base: "a\nb\n", current: "a\nb\n"},
		{name: "empty"},
		{name: "line terminator", base: "a", current: "a\n"},
		{name: "extra blank line", base: "a\n", current: "a\n\n", want: []Hunk{
			{Kind: Added, Start: 1, Count: 1, BaseStart: 1},
		}},
		{name: "blank file line", current: "\n", want: []Hunk{
			{Kind: Added, Count: 1},
		}},
		{name: "CRLF", base: "a\r\nb\r\n", current: "a\nb"},
		{name: "ignore carriage returns", base: "ab\n", current: "a\rb\r\n"},
		{name: "add all", current: "a\nb\n", want: []Hunk{
			{Kind: Added, Count: 2},
		}},
		{name: "delete all", base: "a\nb\n", want: []Hunk{
			{Kind: Deleted, BaseCount: 2},
		}},
		{name: "add middle", base: "a\nd", current: "a\nb\nc\nd", want: []Hunk{
			{Kind: Added, Start: 1, Count: 2, BaseStart: 1},
		}},
		{name: "delete middle", base: "a\nb\nc\nd", current: "a\nd", want: []Hunk{
			{Kind: Deleted, Start: 1, BaseStart: 1, BaseCount: 2},
		}},
		{name: "replace adjacent lines", base: "a\nb\nc\nd", current: "a\nx\ny\nz\nd", want: []Hunk{
			{Kind: Modified, Start: 1, Count: 3, BaseStart: 1, BaseCount: 2},
		}},
		{name: "add first and delete last", base: "a\nb\nc", current: "head\na\nb", want: []Hunk{
			{Kind: Added, Count: 1},
			{Kind: Deleted, Start: 3, BaseStart: 2, BaseCount: 1},
		}},
		{name: "delete first and add last", base: "a\nb\nc", current: "b\nc\ntail", want: []Hunk{
			{Kind: Deleted, BaseCount: 1},
			{Kind: Added, Start: 2, Count: 1, BaseStart: 3},
		}},
		{name: "repeated lines", base: "old\nr\nr\nr\nremove\nr\nr\nkeep", current: "new\nr\nr\nr\nr\nr\nkeep\nlast", want: []Hunk{
			{Kind: Modified, Count: 1, BaseCount: 1},
			{Kind: Deleted, Start: 4, BaseStart: 4, BaseCount: 1},
			{Kind: Added, Start: 7, Count: 1, BaseStart: 8},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := LineChanges(tt.base, tt.current); !slices.Equal(got, tt.want) {
				t.Fatalf("LineChanges() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestLineChangesDenseWithAnchor(t *testing.T) {
	base := strings.Repeat("before\n", 100) + "anchor\n" + strings.Repeat("after\n", 100)
	current := strings.Repeat("left\n", 100) + "anchor\n" + strings.Repeat("right\n", 100)
	want := []Hunk{
		{Kind: Modified, Count: 100, BaseCount: 100},
		{Kind: Modified, Start: 101, Count: 100, BaseStart: 101, BaseCount: 100},
	}
	if got := LineChanges(base, current); !slices.Equal(got, want) {
		t.Fatalf("LineChanges() = %+v, want %+v", got, want)
	}
}

func TestLineChangesPatienceKeepsOrderedAnchors(t *testing.T) {
	var base, current strings.Builder
	for i := range 96 {
		fmt.Fprintf(&base, "old start %d\n", i)
		fmt.Fprintf(&current, "new start %d\n", i)
	}
	base.WriteString("a\nb\nc\n")
	current.WriteString("c\na\nb\n")
	for i := range 96 {
		fmt.Fprintf(&base, "old end %d\n", i)
		fmt.Fprintf(&current, "new end %d\n", i)
	}

	want := []Hunk{
		{Kind: Modified, Count: 97, BaseCount: 96},
		{Kind: Modified, Start: 99, Count: 96, BaseStart: 98, BaseCount: 97},
	}
	if got := LineChanges(base.String(), current.String()); !slices.Equal(got, want) {
		t.Fatalf("LineChanges() = %+v, want %+v", got, want)
	}
}

func repeatedLineChanges() (base, current string, want []Hunk) {
	const lines = 100000
	base = strings.Repeat("same\n", lines)
	var changed strings.Builder
	for i := range lines {
		if i%1000 == 10 {
			changed.WriteString("different\n")
			want = append(want, Hunk{Kind: Modified, Start: i, Count: 1, BaseStart: i, BaseCount: 1})
		} else {
			changed.WriteString("same\n")
		}
	}
	return base, changed.String(), want
}

func TestLineChangesDenseRepeatedLines(t *testing.T) {
	base, current, want := repeatedLineChanges()
	if got := LineChanges(base, current); !slices.Equal(got, want) {
		t.Fatalf("LineChanges() = %+v, want %+v", got, want)
	}
}

func FuzzLineChangesUnchangedRanges(f *testing.F) {
	f.Add("", "\r\n")
	f.Add("a\na\nx\nb\na\ny\na", "a\nb\na\ny\nz")
	f.Add("a\nb\nc\nd\n", "c\na\nd\nb\r\n")
	f.Fuzz(func(t *testing.T, base, current string) {
		baseLines, currentLines := textLines(base), textLines(current)
		basePosition, currentPosition := 0, 0
		for _, hunk := range LineChanges(base, current) {
			if hunk.BaseStart < basePosition || hunk.Start < currentPosition ||
				hunk.BaseCount < 0 || hunk.Count < 0 || hunk.Count+hunk.BaseCount == 0 ||
				hunk.BaseStart > len(baseLines)-hunk.BaseCount ||
				hunk.Start > len(currentLines)-hunk.Count {
				t.Fatalf("invalid hunk %+v after positions %d, %d", hunk, basePosition, currentPosition)
			}
			if !slices.Equal(baseLines[basePosition:hunk.BaseStart], currentLines[currentPosition:hunk.Start]) {
				t.Fatalf("unequal lines before hunk %+v", hunk)
			}
			basePosition, currentPosition = hunk.BaseStart+hunk.BaseCount, hunk.Start+hunk.Count
		}
		if !slices.Equal(baseLines[basePosition:], currentLines[currentPosition:]) {
			t.Fatal("unequal trailing lines after the last hunk")
		}
	})
}

func BenchmarkLineChanges100000(b *testing.B) {
	baseLines := make([]string, 100000)
	for i := range baseLines {
		baseLines[i] = "line " + strconv.Itoa(i)
		if i%7 == 0 {
			baseLines[i] = "repeated"
		}
	}
	base := strings.Join(baseLines, "\n")
	for _, stride := range []int{10000, 250} {
		b.Run(fmt.Sprintf("every_%d_lines", stride), func(b *testing.B) {
			var currentLines []string
			for i, line := range baseLines {
				switch {
				case i%stride == 10:
					currentLines = append(currentLines, "inserted", line)
				case i%stride == 50:
					currentLines = append(currentLines, "changed")
				case i%stride == 90:
				default:
					currentLines = append(currentLines, line)
				}
			}
			current := strings.Join(currentLines, "\n")
			want := len(baseLines) / stride * 3
			b.ReportAllocs()
			for b.Loop() {
				if got := len(LineChanges(base, current)); got != want {
					b.Fatalf("LineChanges() produced %d hunks, want %d", got, want)
				}
			}
		})
	}
	b.Run("dense_repetition", func(b *testing.B) {
		base, current, want := repeatedLineChanges()
		b.ReportAllocs()
		for b.Loop() {
			if got := LineChanges(base, current); !slices.Equal(got, want) {
				b.Fatalf("LineChanges() = %+v, want %+v", got, want)
			}
		}
	})
}
