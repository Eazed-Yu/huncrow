package markdown

import "strings"

// Sparse rows otherwise expand to the product of the column and row counts.
// End a table when another row would exceed its cumulative padding budget.
const maxTablePadding = 1 << 16

func (p *blockParser) openTable(delimiter string, number int) bool {
	if delimiter == "" || !strings.ContainsRune("|:-", rune(delimiter[0])) {
		return false
	}
	aligns := tableAligns(delimiter)
	if len(aligns) == 0 {
		return false
	}
	last := len(p.leaf.lines) - 1
	header := tableCells(p.leaf.lines[last], len(aligns)+1)
	if len(header) != len(aligns) {
		return false
	}
	start := p.leaf.block.EndLine
	if last > 0 {
		p.leaf.lines = p.leaf.lines[:last]
		p.leaf.block.EndLine = start - 1
		p.finishLeaf()
	}
	p.leaf = blockLeaf{block: Block{Kind: BlockTable, StartLine: start, EndLine: number,
		Aligns: aligns, Header: tableInlines(header, len(aligns))}}
	return true
}

func (p *blockParser) addTableRow(line string, number int) bool {
	leaf := &p.leaf
	width := len(leaf.block.Aligns)
	cells := tableCells(line, width)
	missing := width - len(cells)
	if missing > maxTablePadding-leaf.tablePadding {
		return false
	}
	leaf.tablePadding += missing
	leaf.block.Rows = append(leaf.block.Rows, tableInlines(cells, width))
	leaf.block.EndLine = number
	return true
}

func tableAligns(delimiter string) []Align {
	cells := tableCells(delimiter, len(delimiter)+1)
	aligns := make([]Align, len(cells))
	for index, cell := range cells {
		left, right := strings.HasPrefix(cell, ":"), strings.HasSuffix(cell, ":")
		dashes := strings.TrimSuffix(strings.TrimPrefix(cell, ":"), ":")
		if dashes == "" || runLength(dashes, '-') != len(dashes) {
			return nil
		}
		switch {
		case left && right:
			aligns[index] = AlignCenter
		case left:
			aligns[index] = AlignLeft
		case right:
			aligns[index] = AlignRight
		}
	}
	return aligns
}

func tableCells(line string, limit int) []string {
	line = strings.Trim(line, " \t")
	start := 0
	if strings.HasPrefix(line, "|") {
		start = 1
	}
	var cells []string
	for index := start; index < len(line); index++ {
		if line[index] == '\\' && index+1 < len(line) && (line[index+1] == '|' || line[index+1] == '\\') {
			index++
			continue
		}
		if line[index] == '|' {
			cells = append(cells, cleanTableCell(line[start:index]))
			if len(cells) == limit {
				return cells
			}
			start = index + 1
		}
	}
	if start < len(line) || len(cells) == 0 {
		cells = append(cells, cleanTableCell(line[start:]))
	}
	return cells
}

func cleanTableCell(cell string) string {
	// Remove pipe escapes even in code spans, where inline escapes are literal.
	return strings.ReplaceAll(strings.Trim(cell, " \t"), `\|`, `|`)
}

func tableInlines(cells []string, width int) [][]Inline {
	row := make([][]Inline, width)
	for index, cell := range cells {
		row[index] = parseInlines(cell)
	}
	return row
}
