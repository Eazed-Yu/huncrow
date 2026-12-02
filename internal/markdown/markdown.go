// Package markdown parses the CommonMark and GitHub Flavored Markdown features
// represented by its AST.
package markdown

import "strings"

// Document is a parsed Markdown document. Each parse returns an independent AST.
// A shared AST may be read concurrently. Edit it from a single goroutine.
type Document struct {
	Blocks []Block
}

// BlockKind identifies the block syntax represented by a Block.
type BlockKind uint8

const (
	BlockHeading BlockKind = iota
	BlockParagraph
	BlockCode
	BlockQuote
	BlockList
	BlockTable
	BlockThematicBreak
)

// Align is the alignment of a table column.
type Align uint8

const (
	AlignNone Align = iota
	AlignLeft
	AlignCenter
	AlignRight
)

// Block is a Markdown node with a one-based, inclusive source line range.
// Code contains LF-separated content without its final line terminator. For
// ordered lists Start is the first item number. Table rows share the header's
// width. See Document for the concurrency rules that apply to its nodes.
type Block struct {
	Kind               BlockKind
	StartLine, EndLine int
	Level              int
	Slug               string // Empty for headings with no visible text.
	Inlines            []Inline
	Lang, Code         string
	Children           []Block
	Ordered            bool
	Start              int
	Items              []ListItem
	Aligns             []Align
	Header             [][]Inline
	Rows               [][][]Inline
}

// ListItem has a one-based, inclusive source line range and its own child blocks.
// Task and Checked describe an optional checkbox at the start of the item.
// See Document for the concurrency rules that apply to its nodes.
type ListItem struct {
	StartLine, EndLine int
	Task, Checked      bool
	Blocks             []Block
}

// InlineKind identifies the inline syntax represented by an Inline.
type InlineKind uint8

const (
	InlineText InlineKind = iota
	InlineStrong
	InlineEmphasis
	InlineStrike
	InlineCode
	InlineLink
	InlineImage
	InlineLineBreak
)

// Inline is an inline Markdown node. URL and Title belong to links and images.
// See Document for the concurrency rules that apply to its nodes.
type Inline struct {
	Kind             InlineKind
	Text, URL, Title string
	Children         []Inline
}

// Parse returns the AST for src. It normalizes CRLF and CR line endings and
// replaces invalid UTF-8 with the Unicode replacement character. Container
// markers beyond 64 levels are kept as text. A table ends before a row that
// would bring its total number of inserted padding cells above 65,536.
func Parse(src string) Document {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	src = strings.ToValidUTF8(src, "\uFFFD")
	parser := blockParser{containers: []blockContainer{{}}}
	number := 0
	for line := range strings.Lines(src) {
		number++
		parser.consume(blockLine{text: strings.TrimSuffix(line, "\n")}, number)
	}
	parser.finishLeaf()
	parser.closeContainers(1)
	return Document{Blocks: parser.containers[0].blocks}
}
