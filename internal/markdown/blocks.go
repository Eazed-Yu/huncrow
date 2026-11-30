package markdown

import "strings"

// Cap the depth of the returned AST and the work needed to match each line.
const maxBlockDepth = 64

type blockParser struct {
	containers []blockContainer
	leaf       blockLeaf
	slugs      headingSlugs
}

type blockLeaf struct {
	block        Block
	lines        []string
	fence        fenceMarker
	tablePadding int
}

func (p *blockParser) consume(line blockLine, number int) {
	matched, line := p.matchContainers(line, number)
	if matched < len(p.containers) {
		if p.continueLazy(line, matched, number) {
			return
		}
		p.finishLeaf()
		p.closeContainers(matched)
	}
	if p.continueLeaf(line, number) {
		return
	}
	p.finishLeaf()
	p.startBlock(line, number)
}

func (p *blockParser) continueLeaf(line blockLine, number int) bool {
	if p.leaf.block.StartLine == 0 {
		return false
	}
	if p.leaf.block.Kind == BlockCode {
		return p.continueCode(line, number)
	}
	content, indent := line.indent(4)
	blank := blankBlockLine(content.text)
	switch p.leaf.block.Kind {
	case BlockParagraph:
		return !blank && p.continueParagraph(content, indent, number)
	case BlockTable:
		return !blank && !startsBlock(content, indent, false) && p.addTableRow(content.text, number)
	}
	return false
}

func (p *blockParser) continueParagraph(content blockLine, indent, number int) bool {
	if indent < 4 {
		if level := setextLevel(content.text); level != 0 {
			block := p.leaf.block
			block.Kind, block.Level, block.EndLine = BlockHeading, level, number
			p.addHeading(block, paragraphText(p.leaf.lines))
			p.leaf = blockLeaf{}
			return true
		}
		if p.openTable(content.text, number) {
			return true
		}
		if startsBlock(content, indent, true) {
			return false
		}
	}
	p.leaf.addLine(strings.TrimLeft(content.text, " \t"), number)
	return true
}

func (p *blockParser) continueCode(line blockLine, number int) bool {
	content, indent := line.indent(4)
	if fence := p.leaf.fence; fence.marker != 0 {
		if indent < 4 && fence.closes(content.text) {
			p.leaf.block.EndLine = number
			p.finishLeaf()
		} else {
			code, _ := line.indent(fence.indent)
			p.leaf.addLine(code.paddedText(), number)
		}
		return true
	}
	if blankBlockLine(content.text) {
		p.leaf.lines = append(p.leaf.lines, content.paddedText())
		return true
	}
	if indent == 4 {
		p.leaf.addLine(content.paddedText(), number)
		return true
	}
	return false
}

func (p *blockParser) startBlock(line blockLine, number int) {
	for {
		content, indent := line.indent(4)
		if blankBlockLine(content.text) {
			return
		}
		if indent == 4 {
			p.startLeaf(Block{Kind: BlockCode, StartLine: number}, content.paddedText())
			return
		}
		if p.startSimpleBlock(content.text, indent, number) {
			return
		}
		container, rest := openContainer(content, indent, number)
		if container.startLine == 0 {
			p.startLeaf(Block{Kind: BlockParagraph, StartLine: number}, content.text)
			return
		}
		if len(p.containers) > maxBlockDepth {
			p.addBlock(Block{Kind: BlockParagraph, StartLine: number, EndLine: number,
				Inlines: []Inline{{Kind: InlineText, Text: content.text}}})
			return
		}
		p.containers = append(p.containers, container)
		line = rest
	}
}

func (p *blockParser) startSimpleBlock(s string, indent, number int) bool {
	block := Block{StartLine: number, EndLine: number}
	if fence, lang := openingFence(s, indent); fence.marker != 0 {
		block.Kind, block.Lang = BlockCode, lang
		p.leaf = blockLeaf{block: block, fence: fence}
		return true
	}
	if level, title := atxHeading(s); level != 0 {
		block.Kind, block.Level = BlockHeading, level
		p.addHeading(block, title)
		return true
	}
	if thematicBreak(s) {
		block.Kind = BlockThematicBreak
		p.addBlock(block)
		return true
	}
	return false
}

func (p *blockParser) startLeaf(block Block, line string) {
	p.leaf = blockLeaf{block: block}
	p.leaf.addLine(line, block.StartLine)
}

func (leaf *blockLeaf) addLine(line string, number int) {
	leaf.lines = append(leaf.lines, line)
	leaf.block.EndLine = number
}

func (p *blockParser) finishLeaf() {
	block := p.leaf.block
	if block.StartLine == 0 {
		return
	}
	lines := p.leaf.lines
	switch block.Kind {
	case BlockCode:
		if p.leaf.fence.marker == 0 {
			lines = lines[:block.EndLine-block.StartLine+1]
		}
		block.Code = strings.Join(lines, "\n")
	case BlockParagraph:
		container := &p.containers[len(p.containers)-1]
		if container.itemMarker.symbol != 0 && len(container.blocks) == 0 {
			lines[0], container.task, container.checked = takeTaskMarker(lines[0])
		}
		block.Inlines = parseInlines(paragraphText(lines))
	}
	p.addBlock(block)
	p.leaf = blockLeaf{}
}

func paragraphText(lines []string) string {
	last := len(lines) - 1
	lines[last] = strings.TrimRight(lines[last], " \t")
	return strings.Join(lines, "\n")
}

func (p *blockParser) addBlock(block Block) {
	container := &p.containers[len(p.containers)-1]
	container.blocks = append(container.blocks, block)
}

// startsBlock tests whether line starts a block that can interrupt the current
// paragraph or table. Setext and table delimiters depend on the current leaf.
func startsBlock(content blockLine, indent int, inParagraph bool) bool {
	if indent == 4 {
		return !inParagraph
	}
	s := content.text
	if s == "" || s[0] == '>' || thematicBreak(s) {
		return true
	}
	if level, _ := atxHeading(s); level != 0 {
		return true
	}
	if fence, _ := openingFence(s, indent); fence.marker != 0 {
		return true
	}
	marker, rest := readListMarker(content, indent)
	return marker.symbol != 0 && (!inParagraph || marker.interruptsParagraph(rest))
}
