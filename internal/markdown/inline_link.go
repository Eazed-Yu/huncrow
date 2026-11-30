package markdown

import (
	"regexp"
	"strings"
)

type inlineBracket struct {
	index int
	epoch int
	image bool
}

func (p *inlineParser) openBracket(image bool) int {
	end := p.pos + 1
	if image {
		end++
	}
	if len(p.brackets) == maxInlineDepth {
		p.bracketOverflow++
		return end
	}
	p.flushText(p.pos)
	p.brackets = append(p.brackets, inlineBracket{index: len(p.parts), epoch: p.linkEpoch, image: image})
	return p.emit(end, Inline{Kind: InlineText, Text: p.src[p.pos:end]})
}

func (p *inlineParser) closeBracket() int {
	next := p.pos + 1
	if p.bracketOverflow > 0 {
		p.bracketOverflow--
		return next
	}
	if len(p.brackets) == 0 {
		return next
	}
	last := len(p.brackets) - 1
	bracket := p.brackets[last]
	p.brackets = p.brackets[:last]
	if next == len(p.src) || p.src[next] != '(' || (!bracket.image && bracket.epoch != p.linkEpoch) {
		return next
	}
	url, title, consumed := inlineLinkTarget(p.src[next+1:])
	if consumed == 0 {
		return next
	}
	return p.emitLink(bracket, next+1+consumed, url, title)
}

func (p *inlineParser) emitLink(bracket inlineBracket, end int, url, title string) int {
	p.flushText(p.pos)
	start := p.parts[bracket.index].start
	label := resolveInlineParts(p.src, p.parts[bracket.index+1:])
	part := inlinePart{node: Inline{Kind: InlineLink, URL: url, Title: title}, start: start, end: end}
	if bracket.image {
		var alt strings.Builder
		writeInlineAlt(&alt, inlineNodes(label))
		part.node.Kind = InlineImage
		part.node.Text = alt.String()
	} else {
		part = nestInlinePart(p.src, part, label)
	}
	if part.node.Kind == InlineLink {
		// An existing link in a label disables every enclosing link opener.
		p.linkEpoch++
	}
	p.parts = append(p.parts[:bracket.index], part)
	p.plain = end
	return end
}

func writeInlineAlt(alt *strings.Builder, nodes []Inline) {
	for _, node := range nodes {
		switch node.Kind {
		case InlineText, InlineCode, InlineImage:
			alt.WriteString(node.Text)
		case InlineLineBreak:
			alt.WriteByte(' ')
		default:
			writeInlineAlt(alt, node.Children)
		}
	}
}

func inlineLinkTarget(src string) (url, title string, consumed int) {
	start := skipInlineLinkSpace(src, 0)
	if start == len(src) {
		return "", "", 0
	}
	var width int
	if src[start] == '<' {
		url, width = inlineLinkDelimited(src[start:])
		if width == 0 {
			return "", "", 0
		}
	} else {
		width = inlineLinkBareWidth(src[start:])
		if width < 0 {
			return "", "", 0
		}
		url = src[start : start+width]
	}
	pos := start + width
	end := skipInlineLinkSpace(src, pos)
	if end == len(src) {
		return "", "", 0
	}
	if end > pos && (src[end] == '"' || src[end] == '\'' || src[end] == '(') {
		title, width = inlineLinkDelimited(src[end:])
		if width == 0 {
			return "", "", 0
		}
		end = skipInlineLinkSpace(src, end+width)
	}
	if end == len(src) || src[end] != ')' {
		return "", "", 0
	}
	return decodeInlineEscapes(url), decodeInlineEscapes(title), end + 1
}

func inlineLinkBareWidth(src string) int {
	depth := 0
	pos := 0
	for ; pos < len(src); pos++ {
		c := src[pos]
		if c <= ' ' || c == 0x7f || (c == ')' && depth == 0) {
			break
		}
		switch {
		case c == '\\' && pos+1 < len(src) && asciiPunctuation(src[pos+1]):
			pos++
		case c == '(':
			depth++
		case c == ')':
			depth--
		}
		if depth > maxInlineDepth {
			return -1
		}
	}
	if depth != 0 {
		return -1
	}
	return pos
}

func inlineLinkDelimited(src string) (string, int) {
	open := src[0]
	close := open
	switch open {
	case '<':
		close = '>'
	case '(':
		close = ')'
	}
	blankLine := false
	for pos := 1; pos < len(src); pos++ {
		c := src[pos]
		switch {
		case c == close:
			return src[1:pos], pos + 1
		case open == '<' && (c == '\n' || c == '<'), open == '(' && c == '(':
			return "", 0
		case c == '\n':
			if blankLine {
				return "", 0
			}
			blankLine = true
		case c != ' ' && c != '\t':
			blankLine = false
			if c == '\\' && pos+1 < len(src) && asciiPunctuation(src[pos+1]) {
				pos++
			}
		}
	}
	return "", 0
}

func skipInlineLinkSpace(src string, pos int) int {
	lineEnd := false
	for pos < len(src) {
		switch src[pos] {
		case ' ', '\t':
		case '\n':
			if lineEnd {
				return pos
			}
			lineEnd = true
		default:
			return pos
		}
		pos++
	}
	return pos
}

var (
	inlineScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]{1,31}:`)
	inlineEmail  = regexp.MustCompile("^[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@" +
		`[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)
)

func inlineAutolink(src string) (Inline, int) {
	for pos := 1; pos < len(src); pos++ {
		c := src[pos]
		if c == '<' || c <= ' ' || c == 0x7f {
			break
		}
		if c == '>' {
			label := src[1:pos]
			url := label
			if !inlineScheme.MatchString(label) {
				if !inlineEmail.MatchString(label) {
					break
				}
				url = "mailto:" + label
			}
			return Inline{Kind: InlineLink, URL: url, Children: []Inline{{Kind: InlineText, Text: label}}}, pos + 1
		}
	}
	return Inline{}, 0
}
