package colortheme

import (
	"bytes"
	"encoding/json"
	"fmt"
)

func unmarshalJSONC(data []byte, target any) error {
	clean := bytes.Clone(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	if err := maskJSONCComments(clean); err != nil {
		return err
	}
	maskJSONCTrailingCommas(clean)
	return json.Unmarshal(clean, target)
}

// Replace comments with spaces to preserve offsets and keep adjacent JSON
// tokens separate. Quoted strings are passed through to encoding/json.
func maskJSONCComments(data []byte) error {
	for at := 0; at < len(data); {
		start := at
		switch {
		case data[at] == '"':
			at = jsoncQuotedEnd(data, at)
			continue
		case at+1 < len(data) && data[at] == '/' && data[at+1] == '/':
			at += 2
			for at < len(data) && data[at] != '\n' && data[at] != '\r' {
				at++
			}
		case at+1 < len(data) && data[at] == '/' && data[at+1] == '*':
			end := bytes.Index(data[at+2:], []byte("*/"))
			if end < 0 {
				return fmt.Errorf("unterminated block comment at byte %d", at+1)
			}
			at += end + 4
		default:
			at++
			continue
		}
		for i := start; i < at; i++ {
			if data[i] != '\n' && data[i] != '\r' {
				data[i] = ' '
			}
		}
	}
	return nil
}

func maskJSONCTrailingCommas(data []byte) {
	previous, beforePrevious := -1, -1
	for at := 0; at < len(data); at++ {
		switch data[at] {
		case ' ', '\t', '\n', '\r':
			continue
		case '"':
			at = jsoncQuotedEnd(data, at) - 1
		case '}', ']':
			if beforePrevious >= 0 && data[previous] == ',' {
				switch data[beforePrevious] {
				case '{', '[', ',', ':':
				default:
					data[previous] = ' '
				}
			}
		}
		beforePrevious, previous = previous, at
	}
}

func jsoncQuotedEnd(data []byte, start int) int {
	for at := start + 1; at < len(data); at++ {
		switch data[at] {
		case '\\':
			at++
		case '"':
			return at + 1
		}
	}
	return len(data)
}
