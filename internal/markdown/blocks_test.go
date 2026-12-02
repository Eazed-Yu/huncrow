package markdown

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestBlocksHeadingsAndThematicBreaks(t *testing.T) {
	src := "# **你好** ÉtÉ! ###\n## 你好 été\n### Foo-1\n#### Foo\n##### Foo\n###### !!!\n# ###\n" +
		"####### literal\n\nFirst  \nsecond\n -  \n- - -\n***\n_ _ _ _\n"
	blocks := Parse(src).Blocks
	if len(blocks) != 12 {
		t.Fatalf("got %d blocks, want 12: %#v", len(blocks), blocks)
	}
	for index, slug := range []string{"你好-été", "你好-été-1", "foo-1", "foo", "foo-2", "section", ""} {
		block := blocks[index]
		requireBlock(t, block, BlockHeading, index+1, index+1)
		if block.Slug != slug || block.Level != index%6+1 {
			t.Errorf("heading %d has level %d and slug %q, want %d and %q", index, block.Level, block.Slug, index%6+1, slug)
		}
	}
	if got := visibleBlockText(blocks[0].Inlines); got != "你好 ÉtÉ!" {
		t.Errorf("ATX heading text = %q", got)
	}
	if len(blocks[6].Inlines) != 0 {
		t.Errorf("empty ATX heading = %#v", blocks[6].Inlines)
	}
	requireBlock(t, blocks[7], BlockParagraph, 8, 8)
	requireBlock(t, blocks[8], BlockHeading, 10, 12)
	if got := blocks[8]; got.Level != 2 || got.Slug != "first-second" || visibleBlockText(got.Inlines) != "First\nsecond" {
		t.Errorf("Setext heading = %#v", got)
	}
	for i := 9; i < 12; i++ {
		requireBlock(t, blocks[i], BlockThematicBreak, i+4, i+4)
	}

	blocks = Parse("Heading\n====\n\n# literal#\n").Blocks
	requireBlock(t, blocks[0], BlockHeading, 1, 2)
	if blocks[0].Level != 1 || visibleBlockText(blocks[1].Inlines) != "literal#" {
		t.Errorf("Setext level or literal trailing # is incorrect: %#v", blocks)
	}
}

func TestBlocksEmptyHeadingSlugs(t *testing.T) {
	blocks := Parse("#\n# [](target)\n# ` ` &nbsp;\n# section\n# !!!\n").Blocks
	if len(blocks) != 5 {
		t.Fatalf("got %d blocks, want 5", len(blocks))
	}
	for i, want := range []string{"", "", "", "section", "section-1"} {
		requireBlock(t, blocks[i], BlockHeading, i+1, i+1)
		if got := blocks[i].Slug; got != want {
			t.Errorf("heading %d: got slug %q, want %q", i+1, got, want)
		}
	}
}

func TestBlocksParagraphLineBreaks(t *testing.T) {
	blocks := Parse("one\r\n two  \rthree\\\nfour\n \t\n  **five `code` [link](https://example.test)**  \n").Blocks
	if len(blocks) != 2 {
		t.Fatalf("got %d blocks, want 2", len(blocks))
	}
	requireBlock(t, blocks[0], BlockParagraph, 1, 4)
	requireBlock(t, blocks[1], BlockParagraph, 6, 6)
	if got := visibleBlockText(blocks[0].Inlines); got != "one two\nthree\nfour" {
		t.Errorf("paragraph text = %q", got)
	}
	inlines := blocks[1].Inlines
	if len(inlines) != 1 || inlines[0].Kind != InlineStrong || visibleBlockText(inlines) != "five code link" {
		t.Fatalf("trimmed paragraph with nested inlines = %#v", inlines)
	}
	children := inlines[0].Children
	if !slices.ContainsFunc(children, func(node Inline) bool { return node.Kind == InlineCode && node.Text == "code" }) ||
		!slices.ContainsFunc(children, func(node Inline) bool { return node.Kind == InlineLink && node.URL == "https://example.test" }) {
		t.Errorf("strong children = %#v, want code span and link", children)
	}
}

func TestBlocksCode(t *testing.T) {
	src := "  ````go more\r\n  one\r ```\n    two\n\n  ````` \n\n\tfirst\n\n    second\n\n" +
		"~~~ sh metadata\n~~\nlast\n"
	blocks := Parse(src).Blocks
	if len(blocks) != 3 {
		t.Fatalf("got %d blocks, want 3: %#v", len(blocks), blocks)
	}
	for i, want := range []struct {
		start, end int
		lang, code string
	}{
		{1, 6, "go", "one\n```\n  two\n"},
		{8, 10, "", "first\n\nsecond"},
		{12, 14, "sh", "~~\nlast"},
	} {
		requireBlock(t, blocks[i], BlockCode, want.start, want.end)
		if blocks[i].Lang != want.lang || blocks[i].Code != want.code {
			t.Errorf("block %d lang %q code %q, want %q %q", i, blocks[i].Lang, blocks[i].Code, want.lang, want.code)
		}
	}

	blocks = Parse("```\n```\n\n>\t\tquoted\n").Blocks
	requireBlock(t, blocks[0], BlockCode, 1, 2)
	if blocks[0].Code != "" || blocks[1].Children[0].Code != "  quoted" {
		t.Errorf("empty and tab-indented code = %#v", blocks)
	}
}

func TestBlocksNestedContainerLines(t *testing.T) {
	src := "> > # Nested\r\n> > 3) [x] finished\r> >    + [ ] child\n> >\n> >    more detail\n" +
		"> >\n> >    ~~~txt metadata\n> >    data\n> >    ~~~~\n> >\n> >    a | b\n> >    :-- | --:\n" +
		"> >    value\n> >\n> > 4) [X] next\n>\n\nOutside\n"
	blocks := Parse(src).Blocks
	if len(blocks) != 2 {
		t.Fatalf("got %d blocks, want 2: %#v", len(blocks), blocks)
	}
	outer := blocks[0]
	requireBlock(t, outer, BlockQuote, 1, 16)
	if len(outer.Children) != 1 {
		t.Fatalf("outer quote children = %#v", outer.Children)
	}
	inner := outer.Children[0]
	requireBlock(t, inner, BlockQuote, 1, 15)
	if len(inner.Children) != 2 {
		t.Fatalf("inner quote children = %#v", inner.Children)
	}
	requireBlock(t, inner.Children[0], BlockHeading, 1, 1)
	list := inner.Children[1]
	requireBlock(t, list, BlockList, 2, 15)
	if !list.Ordered || list.Start != 3 || len(list.Items) != 2 {
		t.Fatalf("ordered list = %#v", list)
	}
	first, second := list.Items[0], list.Items[1]
	if first.StartLine != 2 || first.EndLine != 13 || !first.Task || !first.Checked || len(first.Blocks) != 5 {
		t.Fatalf("first list item = %#v", first)
	}
	if second.StartLine != 15 || second.EndLine != 15 || !second.Task || !second.Checked || len(second.Blocks) != 1 {
		t.Fatalf("second list item = %#v", second)
	}
	if got := visibleBlockText(second.Blocks[0].Inlines); got != "next" {
		t.Errorf("uppercase checked task text = %q", got)
	}
	requireBlock(t, first.Blocks[0], BlockParagraph, 2, 2)
	if got := visibleBlockText(first.Blocks[0].Inlines); got != "finished" {
		t.Errorf("checked task text = %q", got)
	}
	nested := first.Blocks[1]
	requireBlock(t, nested, BlockList, 3, 3)
	if nested.Ordered || len(nested.Items) != 1 || !nested.Items[0].Task || nested.Items[0].Checked {
		t.Fatalf("nested list = %#v", nested)
	}
	requireBlock(t, first.Blocks[2], BlockParagraph, 5, 5)
	requireBlock(t, first.Blocks[3], BlockCode, 7, 9)
	requireBlock(t, first.Blocks[4], BlockTable, 11, 13)
	if first.Blocks[3].Code != "data" || first.Blocks[3].Lang != "txt" {
		t.Errorf("quoted code = %#v", first.Blocks[3])
	}
	requireBlock(t, blocks[1], BlockParagraph, 18, 18)
}

func TestBlocksLazyContinuationAndInterrupts(t *testing.T) {
	src := "intro\n2. remains text\n1. item\ncontinued\n2. sibling\n\n" +
		"> - > quote\nquoted lazily\n---\n\n- [x]joined\n-\n- last\n\n* separate\n3) new list\n"
	blocks := Parse(src).Blocks
	if len(blocks) != 7 {
		t.Fatalf("got %d blocks, want 7: %#v", len(blocks), blocks)
	}
	requireBlock(t, blocks[0], BlockParagraph, 1, 2)
	requireBlock(t, blocks[1], BlockList, 3, 5)
	items := blocks[1].Items
	if len(items) != 2 || items[0].EndLine != 4 || visibleBlockText(items[0].Blocks[0].Inlines) != "item continued" {
		t.Fatalf("lazy list items = %#v", items)
	}
	requireBlock(t, blocks[2], BlockQuote, 7, 8)
	nested := blocks[2].Children[0].Items[0].Blocks[0]
	requireBlock(t, nested, BlockQuote, 7, 8)
	if got := visibleBlockText(nested.Children[0].Inlines); got != "quote quoted lazily" {
		t.Errorf("lazy quote = %q", got)
	}
	requireBlock(t, blocks[3], BlockThematicBreak, 9, 9)
	requireBlock(t, blocks[4], BlockList, 11, 13)
	if items := blocks[4].Items; len(items) != 3 || items[0].Task || len(items[1].Blocks) != 0 {
		t.Errorf("unchecked list items = %#v", items)
	}
	requireBlock(t, blocks[5], BlockList, 15, 15)
	requireBlock(t, blocks[6], BlockList, 16, 16)
	if !blocks[6].Ordered || blocks[6].Start != 3 {
		t.Errorf("list after changing the marker = %#v", blocks[6])
	}
}

func TestBlocksTables(t *testing.T) {
	src := "prior paragraph\nleft | center | right | default\n:-- | :-: | --: | -\n" +
		"| a\\|b | `\\|` | **\\|** | [link](https://example.test) | excess |\n" +
		"one cell\n| first | second |\n# Heading\n\n| a | b |\n| --- |\n"
	blocks := Parse(src).Blocks
	if len(blocks) != 4 {
		t.Fatalf("got %d blocks, want 4: %#v", len(blocks), blocks)
	}
	requireBlock(t, blocks[0], BlockParagraph, 1, 1)
	table := blocks[1]
	requireBlock(t, table, BlockTable, 2, 6)
	wantAligns := []Align{AlignLeft, AlignCenter, AlignRight, AlignNone}
	if !slices.Equal(table.Aligns, wantAligns) || len(table.Header) != 4 || len(table.Rows) != 3 {
		t.Fatalf("table shape = %#v", table)
	}
	if got := table.Rows[0]; len(got) != 4 || visibleBlockText(got[0]) != "a|b" || got[1][0].Kind != InlineCode ||
		got[1][0].Text != "|" || got[2][0].Kind != InlineStrong || visibleBlockText(got[2]) != "|" || got[3][0].Kind != InlineLink {
		t.Errorf("inline table row = %#v", got)
	}
	if got := table.Rows[1]; len(got) != 4 || visibleBlockText(got[0]) != "one cell" || len(got[3]) != 0 {
		t.Errorf("padded table row = %#v", got)
	}
	requireBlock(t, blocks[2], BlockHeading, 7, 7)
	requireBlock(t, blocks[3], BlockParagraph, 9, 10)
}

func requireBlock(t *testing.T, block Block, kind BlockKind, start, end int) {
	t.Helper()
	if block.Kind != kind || block.StartLine != start || block.EndLine != end {
		t.Fatalf("block kind %d at %d..%d, want kind %d at %d..%d", block.Kind, block.StartLine, block.EndLine, kind, start, end)
	}
}

func visibleBlockText(inlines []Inline) string {
	var text strings.Builder
	for _, inline := range inlines {
		switch {
		case inline.Kind == InlineLineBreak:
			text.WriteByte('\n')
		case len(inline.Children) > 0:
			text.WriteString(visibleBlockText(inline.Children))
		default:
			text.WriteString(inline.Text)
		}
	}
	return text.String()
}

func TestBlocksIndependentAST(t *testing.T) {
	const src = "# **Shared**\n# Shared\n\n> - content\n\n| **cell** |\n| :--- |\n| row |\n"
	baseline := Parse(src)
	for index := range 12 {
		t.Run(strconv.Itoa(index), func(t *testing.T) {
			t.Parallel()
			doc := Parse(src)
			if !reflect.DeepEqual(doc, baseline) || doc.Blocks[1].Slug != "shared-1" {
				t.Fatalf("independent parse changed AST: %#v", doc)
			}
			doc.Blocks[0].Inlines[0].Children[0].Text = "edited"
			doc.Blocks[2].Children[0].Items[0].Blocks[0].Inlines[0].Text = "edited"
			doc.Blocks[3].Aligns[0] = AlignRight
			doc.Blocks[3].Header[0][0].Children[0].Text = "edited"
			doc.Blocks[3].Rows[0][0][0].Text = "edited"
			if !reflect.DeepEqual(Parse(src), baseline) || visibleBlockText(baseline.Blocks[0].Inlines) != "Shared" {
				t.Fatal("AST mutation escaped an independent parse")
			}
		})
	}
}

func TestBlocksTenThousandLines(t *testing.T) {
	const chunk = "# Heading\n\n> - item\n>   continuation\n>\n>   ```sh\n>   echo ok\n>   ```\n\n---\n"
	start := time.Now()
	blocks := Parse(strings.Repeat(chunk, 1000)).Blocks
	t.Logf("parsed 10,000 source lines in %s", time.Since(start))
	if len(blocks) != 3000 {
		t.Fatalf("mixed document has %d blocks, want 3000", len(blocks))
	}
	for group := range 1000 {
		requireBlock(t, blocks[group*3], BlockHeading, group*10+1, group*10+1)
		requireBlock(t, blocks[group*3+1], BlockQuote, group*10+3, group*10+8)
		requireBlock(t, blocks[group*3+2], BlockThematicBreak, group*10+10, group*10+10)
	}
	if first, last := blocks[0].Slug, blocks[len(blocks)-3].Slug; first != "heading" || last != "heading-999" {
		t.Errorf("first and last heading slugs = %q and %q", first, last)
	}
}
