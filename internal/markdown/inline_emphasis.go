package markdown

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func (p *inlineParser) delimiter() int {
	end := inlineRunEnd(p.src, p.pos)
	marker := p.src[p.pos]
	if marker == '~' && end-p.pos != 2 {
		return end
	}
	before, _ := utf8.DecodeLastRuneInString(p.src[:p.pos])
	after, _ := utf8.DecodeRuneInString(p.src[end:])
	beforeSpace := p.pos == 0 || inlineWhitespace(before)
	afterSpace := end == len(p.src) || inlineWhitespace(after)
	beforePunct := unicode.IsPunct(before) || unicode.IsSymbol(before)
	afterPunct := unicode.IsPunct(after) || unicode.IsSymbol(after)
	left := !afterSpace && (!afterPunct || beforeSpace || beforePunct)
	right := !beforeSpace && (!beforePunct || afterSpace || afterPunct)
	if !left && !right {
		return end
	}
	p.emit(end, Inline{Kind: InlineText, Text: p.src[p.pos:end]})
	part := &p.parts[len(p.parts)-1]
	part.marker = marker
	part.runMod = byte((end - p.pos) % 3)
	part.canOpen = left && (marker != '_' || !right || beforePunct)
	part.canClose = right && (marker != '_' || !left || afterPunct)
	return end
}

func inlineWhitespace(r rune) bool {
	return r == '\t' || r == '\n' || r == '\f' || r == '\r' || unicode.Is(unicode.Zs, r)
}

// Each marker has separate opener stacks for the rule of three, so a closer
// can find its nearest eligible opener without searching unmatched runs.
type inlineMatcher struct {
	src     string
	parts   []inlinePart
	openers [3][6][]int
	order   []int
}

func resolveInlineParts(src string, parts []inlinePart) []inlinePart {
	// Each match wraps at least one part between its markers. The output can
	// only consume as much space as the input already read.
	m := inlineMatcher{src: src, parts: parts[:0]}
	for _, part := range parts {
		m.consume(part)
	}
	return m.parts
}

func (m *inlineMatcher) consume(part inlinePart) {
	for part.canClose && part.start < part.end {
		opener := m.nearestOpener(part)
		if opener < 0 {
			break
		}
		part = m.match(opener, part)
	}
	if part.start < part.end {
		m.push(part)
	}
}

func (m *inlineMatcher) nearestOpener(closer inlinePart) int {
	opener := -1
	for class, positions := range &m.openers[closer.markerIndex()] {
		if len(positions) == 0 {
			continue
		}
		if closer.marker != '~' && (closer.canOpen || class >= 3) && int(closer.runMod)+class%3 == 3 {
			continue
		}
		opener = max(opener, positions[len(positions)-1])
	}
	return opener
}

func (m *inlineMatcher) match(index int, closer inlinePart) inlinePart {
	opener := m.parts[index]
	width := 1
	kind := InlineEmphasis
	if closer.marker == '~' {
		width, kind = 2, InlineStrike
	} else if min(opener.end-opener.start, closer.end-closer.start) >= 2 {
		width, kind = 2, InlineStrong
	}
	start, end := opener.end-width, closer.start+width
	part := nestInlinePart(m.src, inlinePart{node: Inline{Kind: kind}, start: start, end: end}, m.parts[index+1:])
	m.truncate(index)
	if opener.start < start {
		opener.end = start
		opener.node.Text = m.src[opener.start:start]
		m.push(opener)
	}
	m.push(part)
	closer.start = end
	closer.node.Text = m.src[end:closer.end]
	return closer
}

func (m *inlineMatcher) push(part inlinePart) {
	if part.canOpen {
		positions := &m.openers[part.markerIndex()][part.openerClass()]
		*positions = append(*positions, len(m.parts))
		m.order = append(m.order, len(m.parts))
	}
	m.parts = append(m.parts, part)
}

func (m *inlineMatcher) truncate(start int) {
	for len(m.order) > 0 {
		last := len(m.order) - 1
		index := m.order[last]
		if index < start {
			break
		}
		part := m.parts[index]
		positions := &m.openers[part.markerIndex()][part.openerClass()]
		*positions = (*positions)[:len(*positions)-1]
		m.order = m.order[:last]
	}
	m.parts = m.parts[:start]
}

func (p inlinePart) markerIndex() int {
	switch p.marker {
	case '_':
		return 1
	case '~':
		return 2
	default:
		return 0
	}
}

func (p inlinePart) openerClass() int {
	class := int(p.runMod)
	if p.canClose {
		class += 3
	}
	return class
}

func nestInlinePart(src string, parent inlinePart, children []inlinePart) inlinePart {
	for _, child := range children {
		if child.height == maxInlineDepth {
			// Keep the limit on the collapsed span so outer containers can
			// reuse the source slice without repeatedly copying its text.
			parent.node = Inline{Kind: InlineText, Text: src[parent.start:parent.end]}
			parent.height = maxInlineDepth
			return parent
		}
		parent.height = max(parent.height, child.height+1)
	}
	parent.node.Children = inlineNodes(children)
	return parent
}

func inlineNodes(parts []inlinePart) []Inline {
	var nodes []Inline
	for pos := 0; pos < len(parts); {
		part := parts[pos]
		pos++
		if part.node.Kind == InlineText && pos < len(parts) && parts[pos].node.Kind == InlineText {
			part.node.Text, pos = joinInlineText(parts, part.node.Text, pos)
		}
		nodes = append(nodes, part.node)
	}
	return nodes
}

func joinInlineText(parts []inlinePart, first string, pos int) (string, int) {
	var text strings.Builder
	text.WriteString(first)
	for pos < len(parts) && parts[pos].node.Kind == InlineText {
		text.WriteString(parts[pos].node.Text)
		pos++
	}
	return text.String(), pos
}
