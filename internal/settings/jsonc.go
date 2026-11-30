package settings

import (
	"bytes"
	"encoding/json"
)

const lineBreaks = "\r\n"

type property struct {
	key        string
	value      json.RawMessage
	start      int
	valueStart int
	end        int
	comma      int
}

type document struct {
	properties        []property
	masked            []byte
	multilineComments []commentSpan
	close             int
}

type commentSpan struct{ start, end int }

func parseDocument(source []byte) (document, *Warning) {
	file, warning := maskComments(source)
	if warning != nil {
		return document{}, warning
	}
	clean := bytes.Clone(file.masked)
	maskTrailingCommas(clean)
	if err := json.Unmarshal(clean, new(json.RawMessage)); err != nil {
		offset := err.(*json.SyntaxError).Offset
		return document{}, &Warning{Line: sourceLine(source, max(0, int(offset)-1)), Msg: err.Error()}
	}
	open := skipSpace(clean, 0)
	if clean[open] != '{' {
		return document{}, &Warning{Line: sourceLine(source, open), Msg: "expected a settings object"}
	}
	return readProperties(file, clean, open)
}

func readProperties(file document, clean []byte, open int) (document, *Warning) {
	masked := file.masked
	dec := json.NewDecoder(bytes.NewReader(clean))
	if _, err := dec.Token(); err != nil {
		return document{}, &Warning{Line: sourceLine(masked, open), Msg: err.Error()}
	}
	start := skipSpace(masked, open+1)
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return document{}, &Warning{Line: sourceLine(masked, start), Msg: err.Error()}
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return document{}, &Warning{Line: sourceLine(masked, start), Msg: err.Error()}
		}
		end := int(dec.InputOffset())
		comma := -1
		next := skipSpace(masked, end)
		if masked[next] == ',' {
			comma = next
			next = skipSpace(masked, comma+1)
		}
		file.properties = append(file.properties, property{key.(string), value, start, end - len(value), end, comma})
		start = next
	}
	file.close = start
	return file, nil
}

// Masking preserves the byte offsets and line numbers of the original file.
func maskComments(source []byte) (document, *Warning) {
	file := document{masked: bytes.Clone(source)}
	for at := 0; at < len(source); {
		start := at
		switch {
		case source[at] == '"':
			at = quotedEnd(source, at)
			continue
		case at+1 < len(source) && source[at] == '/' && source[at+1] == '/':
			at += 2
			for at < len(source) && source[at] != '\n' && source[at] != '\r' {
				at++
			}
		case at+1 < len(source) && source[at] == '/' && source[at+1] == '*':
			end := bytes.Index(source[at+2:], []byte("*/"))
			if end < 0 {
				return document{}, &Warning{Line: sourceLine(source, start), Msg: "unterminated block comment"}
			}
			at += end + 4
			if bytes.ContainsAny(source[start:at], lineBreaks) {
				file.multilineComments = append(file.multilineComments, commentSpan{start, at})
			}
		default:
			at++
			continue
		}
		for index := start; index < at; index++ {
			if file.masked[index] != '\n' && file.masked[index] != '\r' {
				file.masked[index] = ' '
			}
		}
	}
	return file, nil
}

func maskTrailingCommas(data []byte) {
	previous, beforePrevious := -1, -1
	for at := 0; at < len(data); at++ {
		switch data[at] {
		case ' ', '\t', '\n', '\r':
			continue
		case '"':
			at = quotedEnd(data, at) - 1
		case '}', ']':
			if beforePrevious >= 0 && data[previous] == ',' && !bytes.ContainsRune([]byte("{[,"), rune(data[beforePrevious])) {
				data[previous] = ' '
			}
		}
		beforePrevious, previous = previous, at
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

func skipSpace(data []byte, start int) int {
	for at := start; at < len(data); at++ {
		switch data[at] {
		case ' ', '\t', '\n', '\r':
		default:
			return at
		}
	}
	return len(data)
}

func sourceLine(data []byte, offset int) int {
	line := 1
	for index, char := range data[:offset] {
		if char == '\n' || char == '\r' && (index+1 == len(data) || data[index+1] != '\n') {
			line++
		}
	}
	return line
}
