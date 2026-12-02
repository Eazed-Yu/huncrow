package vscodeimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/Licoy/huncrow/internal/fsutil"
)

func readJSONC(path string, opener byte, target any) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fsutil.ErrNotRegular
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return decodeJSONC(data, opener, target)
}

// decodeJSONC consumes data, masking comments and trailing commas in place.
func decodeJSONC(data []byte, opener byte, target any) error {
	clean := bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if err := maskComments(clean); err != nil {
		return err
	}
	maskTrailingCommas(clean)
	trimmed := bytes.TrimLeft(clean, " \t\r\n")
	if len(trimmed) == 0 || trimmed[0] != opener {
		return fmt.Errorf("expected JSON starting with %q", opener)
	}
	return json.Unmarshal(clean, target)
}

// Mask comments and trailing commas to retain the parser's byte offsets.
func maskComments(data []byte) error {
	for at := 0; at < len(data); {
		start := at
		switch {
		case data[at] == '"':
			at = quotedEnd(data, at)
			continue
		case bytes.HasPrefix(data[at:], []byte("//")):
			end := bytes.IndexAny(data[at:], "\r\n")
			if end < 0 {
				end = len(data) - at
			}
			at += end
		case bytes.HasPrefix(data[at:], []byte("/*")):
			end := bytes.Index(data[at+2:], []byte("*/"))
			if end < 0 {
				return errors.New("unterminated block comment")
			}
			at += end + 4
		default:
			at++
			continue
		}
		for i := start; i < at; i++ {
			if data[i] != '\r' && data[i] != '\n' {
				data[i] = ' '
			}
		}
	}
	return nil
}

func maskTrailingCommas(data []byte) {
	const space = " \t\r\n"
	var previous byte
	for at := 0; at < len(data); at++ {
		char := data[at]
		switch char {
		case ' ', '\t', '\r', '\n':
			continue
		case '"':
			at = quotedEnd(data, at) - 1
		case ',':
			if previous != 0 && !bytes.ContainsRune([]byte("{[,:"), rune(previous)) {
				next := bytes.TrimLeft(data[at+1:], space)
				if len(next) > 0 && (next[0] == '}' || next[0] == ']') {
					data[at] = ' '
				}
			}
		}
		previous = char
	}
}

func quotedEnd(data []byte, start int) int {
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
