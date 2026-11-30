package markdown

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// A frame is either the document, a quote, or a list item. Sibling items with
// the same marker are grouped when their frames are closed.
type blockContainer struct {
	blocks       []Block
	startLine    int
	markerLine   int
	itemMarker   listMarker
	previousList byte
	itemContent  bool
	task         bool
	checked      bool
}

func openContainer(content blockLine, indent, number int) (blockContainer, blockLine) {
	if content.text[0] == '>' {
		return blockContainer{startLine: number, markerLine: number}, afterQuoteMarker(content)
	}
	if marker, rest := readListMarker(content, indent); marker.symbol != 0 {
		return blockContainer{startLine: number, markerLine: number, itemMarker: marker,
			itemContent: !blankBlockLine(rest.text)}, rest
	}
	return blockContainer{}, content
}

func (p *blockParser) matchContainers(line blockLine, number int) (int, blockLine) {
	for index := 1; index < len(p.containers); index++ {
		container := &p.containers[index]
		if container.itemMarker.symbol == 0 {
			content, indent := line.indent(4)
			if indent == 4 || content.text == "" || content.text[0] != '>' {
				return index, line
			}
			line = afterQuoteMarker(content)
			container.markerLine = number
			continue
		}
		rest, indent := line.indent(container.itemMarker.indent)
		blank := blankBlockLine(rest.text)
		if (blank && !container.itemContent) || (!blank && indent < container.itemMarker.indent) {
			return index, line
		}
		container.itemContent = container.itemContent || !blank
		line = rest
	}
	return len(p.containers), line
}

func (p *blockParser) continueLazy(line blockLine, matched, number int) bool {
	if p.leaf.block.Kind != BlockParagraph {
		return false
	}
	content, indent := line.indent(4)
	if blankBlockLine(content.text) || startsBlock(content, indent, true) {
		return false
	}
	if p.containers[matched].itemMarker.symbol != 0 && indent < 4 {
		// At a list boundary, a marker can start an item or a new list even
		// where it would be unable to interrupt an ordinary paragraph.
		marker, _ := readListMarker(content, indent)
		if marker.symbol != 0 {
			return false
		}
	}
	p.leaf.addLine(strings.TrimLeft(content.text, " \t"), number)
	return true
}

func (p *blockParser) closeContainers(keep int) {
	for len(p.containers) > keep {
		index := len(p.containers) - 1
		container := p.containers[index]
		p.containers[index] = blockContainer{}
		p.containers = p.containers[:index]
		end := container.markerLine
		if size := len(container.blocks); size > 0 {
			end = max(end, container.blocks[size-1].EndLine)
		}
		if container.itemMarker.symbol == 0 {
			p.addBlock(Block{Kind: BlockQuote, StartLine: container.startLine, EndLine: end,
				Children: container.blocks})
		} else {
			p.addListItem(container.itemMarker, ListItem{StartLine: container.startLine, EndLine: end,
				Task: container.task, Checked: container.checked, Blocks: container.blocks})
		}
	}
}

func (p *blockParser) addListItem(marker listMarker, item ListItem) {
	parent := &p.containers[len(p.containers)-1]
	last := len(parent.blocks) - 1
	if last < 0 || parent.blocks[last].Kind != BlockList || parent.previousList != marker.symbol {
		parent.blocks = append(parent.blocks, Block{Kind: BlockList, StartLine: item.StartLine,
			Ordered: marker.ordered(), Start: marker.start})
		parent.previousList = marker.symbol
		last++
	}
	list := &parent.blocks[last]
	list.Items = append(list.Items, item)
	list.EndLine = item.EndLine
}

func afterQuoteMarker(content blockLine) blockLine {
	rest, _ := content.advance(1).indent(1)
	return rest
}

type listMarker struct {
	symbol byte
	start  int
	indent int
}

func (marker listMarker) ordered() bool {
	return marker.symbol == '.' || marker.symbol == ')'
}

func (marker listMarker) interruptsParagraph(rest blockLine) bool {
	return (!marker.ordered() || marker.start == 1) && !blankBlockLine(rest.text)
}

func readListMarker(content blockLine, indent int) (listMarker, blockLine) {
	s := content.text
	if s == "" {
		return listMarker{}, content
	}
	var marker listMarker
	var width int
	switch s[0] {
	case '-', '+', '*':
		marker.symbol, width = s[0], 1
	default:
		marker, width = readOrderedMarker(s)
	}
	if width == 0 || (width < len(s) && !blockSpace(s[width])) {
		return listMarker{}, content
	}
	afterMarker := content.advance(width)
	rest, spacing := afterMarker.indent(5)
	if spacing == 5 || blankBlockLine(rest.text) {
		// An empty item or leading indented code uses a single column of padding.
		rest, _ = afterMarker.indent(1)
		spacing = 1
	}
	marker.indent = indent + width + spacing
	return marker, rest
}

func readOrderedMarker(s string) (listMarker, int) {
	width, start := 0, 0
	for width < len(s) && width < 9 && '0' <= s[width] && s[width] <= '9' {
		start = start*10 + int(s[width]-'0')
		width++
	}
	if width == 0 || width == len(s) || (s[width] != '.' && s[width] != ')') {
		return listMarker{}, 0
	}
	return listMarker{symbol: s[width], start: start}, width + 1
}

func takeTaskMarker(s string) (text string, task, checked bool) {
	if len(s) < 3 || s[0] != '[' {
		return s, false, false
	}
	value, width := utf8.DecodeRuneInString(s[1:])
	end := width + 1
	checked = value == 'x' || value == 'X'
	if end >= len(s) || s[end] != ']' || (!checked && !unicode.IsSpace(value)) {
		return s, false, false
	}
	tail := s[end+1:]
	trimmed := strings.TrimLeftFunc(tail, unicode.IsSpace)
	if tail != "" && len(trimmed) == len(tail) {
		return s, false, false
	}
	return trimmed, true, checked
}
