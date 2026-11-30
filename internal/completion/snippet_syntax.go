package completion

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const snippetName = `(?:[0-9]+|[A-Za-z_][A-Za-z0-9_]*)`

var snippetReference = regexp.MustCompile(`^\$(?:\{` + snippetName + `[}:]|` + snippetName + `)`)

// validateSnippet checks tab stops, variables and nested defaults in the built-in
// templates. Plain code outside a default is text, including ordinary braces.
// ponytail: choices and transforms are outside the catalog's simple syntax.
func validateSnippet(body string) error {
	depth := 0
	hasFinalStop := false
	for offset := 0; offset < len(body); offset++ {
		switch body[offset] {
		case '\\':
			if offset+1 < len(body) && strings.ContainsRune(`\$}`, rune(body[offset+1])) {
				offset++
			}
		case '$':
			reference := snippetReference.FindString(body[offset:])
			if reference == "" {
				return fmt.Errorf("invalid snippet reference at byte %d", offset)
			}
			finalStop, err := isFinalSnippetStop(reference)
			if err != nil {
				return fmt.Errorf("tab stop at byte %d: %w", offset, err)
			}
			if hasFinalStop && finalStop {
				return fmt.Errorf("repeated final tab stop at byte %d", offset)
			}
			hasFinalStop = hasFinalStop || finalStop
			if reference[len(reference)-1] == ':' {
				depth++
			}
			offset += len(reference) - 1
		case '}':
			if depth > 0 {
				depth--
			}
		}
	}
	if depth != 0 {
		return fmt.Errorf("unclosed snippet default")
	}
	return nil
}

func isFinalSnippetStop(reference string) (bool, error) {
	name := strings.Trim(reference, "${}:")
	if name[0] < '0' || name[0] > '9' {
		return false, nil
	}
	index, err := strconv.ParseUint(name, 10, 64)
	return index == 0, err
}
