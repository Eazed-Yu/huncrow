package markdown

import (
	"html"
	"regexp"
	"strings"
)

const maxInlineDepth = 32

type inlinePart struct {
	node               Inline
	start, end, height int
	marker, runMod     byte
	canOpen, canClose  bool
}

type inlineParser struct {
	src             string
	pos, plain      int
	parts           []inlinePart
	backticks       map[int][]int
	brackets        []inlineBracket
	bracketOverflow int
	linkEpoch       int
}

func parseInlines(src string) []Inline {
	p := inlineParser{src: src}
	for p.pos < len(src) {
		p.pos = p.scan()
	}
	p.flushText(len(src))
	return inlineNodes(resolveInlineParts(src, p.parts))
}

func (p *inlineParser) scan() int {
	pos := p.pos
	switch p.src[pos] {
	case '\\':
		if pos+1 < len(p.src) && p.src[pos+1] == '\n' {
			return p.lineBreak(pos+1, true)
		}
		fallthrough
	case '&':
		if decoded, consumed := inlineEscape(p.src[pos:]); consumed != 0 {
			return p.emit(pos+consumed, Inline{Kind: InlineText, Text: decoded})
		}
	case '\n':
		return p.lineBreak(pos, false)
	case '`':
		return p.codeSpan()
	case '*', '_', '~':
		return p.delimiter()
	case '[':
		return p.openBracket(false)
	case '!':
		if pos+1 < len(p.src) && p.src[pos+1] == '[' {
			return p.openBracket(true)
		}
	case ']':
		return p.closeBracket()
	case '<':
		if node, consumed := inlineAutolink(p.src[pos:]); consumed != 0 {
			p.linkEpoch++
			p.emit(pos+consumed, node)
			p.parts[len(p.parts)-1].height = 1
			return pos + consumed
		}
	}
	return pos + 1
}

func (p *inlineParser) flushText(end int) {
	if p.plain < end {
		p.parts = append(p.parts, inlinePart{
			node: Inline{Kind: InlineText, Text: p.src[p.plain:end]}, start: p.plain, end: end,
		})
	}
	p.plain = end
}

func (p *inlineParser) emit(end int, node Inline) int {
	p.flushText(p.pos)
	p.parts = append(p.parts, inlinePart{node: node, start: p.pos, end: end})
	p.plain = end
	return end
}

func (p *inlineParser) lineBreak(lf int, escaped bool) int {
	end := lf + 1
	for end < len(p.src) && (p.src[end] == ' ' || p.src[end] == '\t') {
		end++
	}
	pending := p.src[p.plain:p.pos]
	if !escaped {
		p.flushText(p.plain + len(strings.TrimRight(pending, " \t")))
		p.plain = p.pos
	}
	if escaped || strings.HasSuffix(pending, "  ") {
		return p.emit(end, Inline{Kind: InlineLineBreak})
	}
	return p.emit(end, Inline{Kind: InlineText, Text: " "})
}

func (p *inlineParser) codeSpan() int {
	if p.backticks == nil {
		p.backticks = backtickRuns(p.src)
	}
	end := inlineRunEnd(p.src, p.pos)
	width := end - p.pos
	positions := p.backticks[width]
	for len(positions) != 0 && positions[0] <= p.pos {
		positions = positions[1:]
	}
	p.backticks[width] = positions
	if len(positions) == 0 {
		return end
	}
	text := strings.ReplaceAll(p.src[end:positions[0]], "\n", " ")
	if len(text) > 1 && text[0] == ' ' && text[len(text)-1] == ' ' && strings.Trim(text, " ") != "" {
		text = text[1 : len(text)-1]
	}
	return p.emit(positions[0]+width, Inline{Kind: InlineCode, Text: text})
}

// Keep a forward cursor for each run length so unmatched runs never rescan the suffix.
func backtickRuns(src string) map[int][]int {
	runs := make(map[int][]int)
	for pos := 0; pos < len(src); {
		next := strings.IndexByte(src[pos:], '`')
		if next < 0 {
			break
		}
		start := pos + next
		pos = inlineRunEnd(src, start)
		width := pos - start
		runs[width] = append(runs[width], start)
	}
	return runs
}

func inlineRunEnd(src string, start int) int {
	end := start + 1
	for end < len(src) && src[end] == src[start] {
		end++
	}
	return end
}

var inlineEntity = regexp.MustCompile(`^&(?:[A-Za-z][A-Za-z0-9]{0,30}|#[0-9]{1,7}|#[xX][0-9A-Fa-f]{1,6});`)

func inlineEscape(src string) (string, int) {
	if src[0] == '\\' && len(src) > 1 && asciiPunctuation(src[1]) {
		return src[1:2], 2
	}
	if src[0] != '&' {
		return "", 0
	}
	entity := inlineEntity.FindString(src)
	if entity == "" {
		return "", 0
	}
	decoded := html.UnescapeString(entity)
	// html.UnescapeString also accepts a partial match against a legacy name.
	// An unmatched suffix leaves the final semicolon behind.
	if strings.HasSuffix(decoded, ";") && decoded != ";" {
		return "", 0
	}
	return decoded, len(entity)
}

func asciiPunctuation(c byte) bool {
	return '!' <= c && c <= '/' || ':' <= c && c <= '@' || '[' <= c && c <= '`' || '{' <= c && c <= '~'
}

func decodeInlineEscapes(src string) string {
	var text strings.Builder
	start := 0
	for pos := 0; pos < len(src); {
		decoded, consumed := inlineEscape(src[pos:])
		if consumed == 0 {
			pos++
			continue
		}
		text.WriteString(src[start:pos])
		text.WriteString(decoded)
		pos += consumed
		start = pos
	}
	if start == 0 {
		return src
	}
	text.WriteString(src[start:])
	return text.String()
}
