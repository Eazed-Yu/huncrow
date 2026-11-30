package markdown

import (
	"strings"
	"testing"
)

func TestBlocksDepthAndInvalidUTF8(t *testing.T) {
	const depth = 1500
	src := strings.Repeat("> ", depth) + "bad \xff\xfe **text**\n\n# Outside\n"
	blocks := Parse(src).Blocks
	if len(blocks) != 2 {
		t.Fatalf("got %d root blocks, want 2", len(blocks))
	}
	requireBlock(t, blocks[1], BlockHeading, 3, 3)
	current := blocks[0]
	for range maxBlockDepth {
		requireBlock(t, current, BlockQuote, 1, 1)
		if len(current.Children) != 1 {
			t.Fatalf("quote has %d children, want 1", len(current.Children))
		}
		current = current.Children[0]
	}
	requireBlock(t, current, BlockParagraph, 1, 1)
	want := strings.Repeat("> ", depth-maxBlockDepth) + "bad \uFFFD **text**"
	if len(current.Inlines) != 1 || current.Inlines[0].Kind != InlineText || current.Inlines[0].Text != want {
		t.Fatal("over-depth markup must remain literal text with valid UTF-8")
	}
}

func TestBlocksTablePaddingLimit(t *testing.T) {
	const width = 257
	const rows = maxTablePadding / (width - 1)
	src := strings.Repeat("| head ", width) + "|\n" + strings.Repeat("| --- ", width) + "|\n" +
		strings.Repeat("only one\n", rows+2)
	blocks := Parse(src).Blocks
	if len(blocks) != 2 {
		t.Fatalf("got %d blocks, want table and trailing paragraph", len(blocks))
	}
	table := blocks[0]
	requireBlock(t, table, BlockTable, 1, rows+2)
	if len(table.Rows) != rows || len(table.Rows[rows-1]) != width {
		t.Fatalf("table has %d rows, want %d rows of %d cells", len(table.Rows), rows, width)
	}
	requireBlock(t, blocks[1], BlockParagraph, rows+3, rows+4)
	if got := visibleBlockText(blocks[1].Inlines); got != "only one only one" {
		t.Errorf("rows past the padding limit = %q", got)
	}
}
