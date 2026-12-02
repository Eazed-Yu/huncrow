package markdown

import (
	"strconv"
	"strings"
	"unicode"
)

type blockLine struct {
	text    string
	column  int
	padding int // Remaining columns of a partially consumed tab.
}

func (line blockLine) indent(limit int) (blockLine, int) {
	start := line.column
	for line.column-start < limit {
		if line.padding == 0 {
			if line.text == "" || !blockSpace(line.text[0]) {
				break
			}
			line.padding = 1
			if line.text[0] == '\t' {
				line.padding = 4 - line.column%4
			}
			line.text = line.text[1:]
		}
		span := min(line.padding, limit-(line.column-start))
		line.column += span
		line.padding -= span
	}
	return line, line.column - start
}

func (line blockLine) advance(bytes int) blockLine {
	line.text = line.text[bytes:]
	line.column += bytes
	return line
}

func (line blockLine) paddedText() string {
	return "   "[:line.padding] + line.text
}

func blockSpace(b byte) bool { return b == ' ' || b == '\t' }

func blankBlockLine(s string) bool {
	return strings.TrimLeft(s, " \t") == ""
}

func runLength(s string, marker byte) int {
	n := 0
	for n < len(s) && s[n] == marker {
		n++
	}
	return n
}

func atxHeading(s string) (int, string) {
	level := runLength(s, '#')
	if level == 0 || level > 6 || (level < len(s) && !blockSpace(s[level])) {
		return 0, ""
	}
	title := strings.Trim(s[level:], " \t")
	tail := strings.TrimRight(title, "#")
	if tail == "" || (len(tail) < len(title) && blockSpace(tail[len(tail)-1])) {
		title = strings.TrimRight(tail, " \t")
	}
	return level, title
}

func setextLevel(s string) int {
	if s == "" || (s[0] != '=' && s[0] != '-') {
		return 0
	}
	if !blankBlockLine(s[runLength(s, s[0]):]) {
		return 0
	}
	if s[0] == '=' {
		return 1
	}
	return 2
}

func thematicBreak(s string) bool {
	if s == "" || (s[0] != '-' && s[0] != '*' && s[0] != '_') {
		return false
	}
	count := 0
	for i := range len(s) {
		if s[i] == s[0] {
			count++
		} else if !blockSpace(s[i]) {
			return false
		}
	}
	return count >= 3
}

type fenceMarker struct {
	marker         byte
	length, indent int
}

func openingFence(s string, indent int) (fenceMarker, string) {
	if s == "" || (s[0] != '`' && s[0] != '~') {
		return fenceMarker{}, ""
	}
	length := runLength(s, s[0])
	info := strings.TrimSpace(s[length:])
	if length < 3 || (s[0] == '`' && strings.ContainsRune(info, '`')) {
		return fenceMarker{}, ""
	}
	if end := strings.IndexFunc(info, unicode.IsSpace); end >= 0 {
		info = info[:end]
	}
	return fenceMarker{marker: s[0], length: length, indent: indent}, info
}

func (fence fenceMarker) closes(s string) bool {
	length := runLength(s, fence.marker)
	return length >= fence.length && blankBlockLine(s[length:])
}

type headingSlugs struct {
	used map[string]struct{}
	next map[string]int
}

func (p *blockParser) addHeading(block Block, title string) {
	block.Inlines = parseInlines(title)
	var slug slugText
	slug.addInlines(block.Inlines)
	if slug.visible {
		block.Slug = p.slugs.unique(slug.text.String())
	}
	p.addBlock(block)
}

func (slugs *headingSlugs) unique(base string) string {
	if base == "" {
		base = "section"
	}
	if slugs.used == nil {
		slugs.used = make(map[string]struct{})
		slugs.next = make(map[string]int)
	}
	for suffix := slugs.next[base]; ; suffix++ {
		candidate := base
		if suffix != 0 {
			candidate += "-" + strconv.Itoa(suffix)
		}
		if _, exists := slugs.used[candidate]; !exists {
			slugs.used[candidate] = struct{}{}
			slugs.next[base] = suffix + 1
			return candidate
		}
	}
}

type slugText struct {
	text      strings.Builder
	separator bool
	visible   bool
}

func (slug *slugText) addInlines(inlines []Inline) {
	for _, inline := range inlines {
		switch {
		case inline.Kind == InlineLineBreak:
			slug.separator = true
		case len(inline.Children) > 0:
			slug.addInlines(inline.Children)
		default:
			slug.addText(inline.Text)
		}
	}
}

func (slug *slugText) addText(s string) {
	for _, r := range s {
		slug.visible = slug.visible || !unicode.IsSpace(r)
		switch {
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			if slug.separator && slug.text.Len() > 0 {
				slug.text.WriteByte('-')
			}
			slug.separator = false
			slug.text.WriteRune(unicode.ToLower(r))
		case unicode.IsSpace(r) || r == '-':
			slug.separator = true
		}
	}
}
