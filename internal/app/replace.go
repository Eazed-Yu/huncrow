package app

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Licoy/huncrow/internal/search"
)

// replaceText replaces the matches of q in text with repl, as search's
// Replace does in files: line by line, with $1 and the like expanded in a
// regular expression's replacement, and only whole words when q asks. It
// returns the text and the count of matches replaced.
func replaceText(q search.Query, repl, text string) (string, int, error) {
	if q.Pattern == "" {
		return text, 0, nil
	}
	pattern := q.Pattern
	if !q.Regex {
		pattern = regexp.QuoteMeta(pattern)
	}
	if !q.CaseSensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return text, 0, err
	}
	var b strings.Builder
	count := 0
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			b.WriteByte('\n')
		}
		last := 0
		for _, m := range re.FindAllStringSubmatchIndex(line, -1) {
			if m[0] == m[1] && m[0] < last || q.WholeWord && !wholeWord(line, m[0], m[1]) {
				continue
			}
			b.WriteString(line[last:m[0]])
			if q.Regex {
				b.Write(re.ExpandString(nil, repl, line, m))
			} else {
				b.WriteString(repl)
			}
			last = m[1]
			count++
		}
		b.WriteString(line[last:])
	}
	if count == 0 {
		return text, 0, nil
	}
	return b.String(), count, nil
}

// wholeWord reports whether line[start:end] stands as a word: no letter,
// digit or underscore touches it.
func wholeWord(line string, start, end int) bool {
	if start > 0 {
		if r, _ := utf8.DecodeLastRuneInString(line[:start]); isWordRune(r) {
			return false
		}
	}
	if end < len(line) {
		if r, _ := utf8.DecodeRuneInString(line[end:]); isWordRune(r) {
			return false
		}
	}
	return true
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsNumber(r)
}
