package app

import (
	"fmt"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"

	"github.com/Licoy/huncrow/internal/document"
)

// The document package owns disk writes, and its encoding-only helper is
// private. Git resolves from bytes, so encode here in memory with the same
// catalog and reject any transformation that cannot round-trip.
func encodeMergeText(text string, enc document.Encoding) ([]byte, error) {
	var codec encoding.Encoding
	prefix := ""
	switch enc {
	case document.UTF8:
		return []byte(text), nil
	case document.UTF8BOM:
		return []byte("\xef\xbb\xbf" + text), nil
	case document.UTF16LE:
		codec, prefix = unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM), "\xff\xfe"
	case document.UTF16BE:
		codec, prefix = unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM), "\xfe\xff"
	case document.GBK:
		codec = simplifiedchinese.GBK
	case document.GB18030:
		codec = simplifiedchinese.GB18030
	case document.Big5:
		codec = traditionalchinese.Big5
	case document.ShiftJIS:
		codec = japanese.ShiftJIS
	case document.Latin1:
		codec = charmap.ISO8859_1
	default:
		return nil, fmt.Errorf("%w: %q", document.ErrUnsupported, enc)
	}
	data, err := codec.NewEncoder().String(text)
	if err != nil {
		return nil, fmt.Errorf("%w: %q: %w", document.ErrUnsupported, enc, err)
	}
	decoded, err := codec.NewDecoder().String(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %q: %w", document.ErrUnsupported, enc, err)
	}
	if decoded != text {
		return nil, fmt.Errorf("%w: %q changes characters", document.ErrUnsupported, enc)
	}
	return []byte(prefix + data), nil
}
