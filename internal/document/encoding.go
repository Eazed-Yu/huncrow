package document

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

const (
	utf8Signature    = "\xef\xbb\xbf"
	utf16LESignature = "\xff\xfe"
	utf16BESignature = "\xfe\xff"
)

// Encodings returns a fresh list of the encodings supported for loading and saving.
func Encodings() []Encoding {
	return []Encoding{UTF8, UTF8BOM, UTF16LE, UTF16BE, GBK, GB18030, Big5, ShiftJIS, Latin1}
}

func detectBOM(data []byte) (Encoding, int) {
	switch {
	case bytes.HasPrefix(data, []byte(utf8Signature)):
		return UTF8BOM, len(utf8Signature)
	case bytes.HasPrefix(data, []byte(utf16LESignature)):
		return UTF16LE, len(utf16LESignature)
	case bytes.HasPrefix(data, []byte(utf16BESignature)):
		return UTF16BE, len(utf16BESignature)
	default:
		return "", 0
	}
}

func decodeText(data []byte, requested, fallback Encoding) (string, Encoding, error) {
	bomEncoding, bomSize := detectBOM(data)
	enc := requested
	switch {
	case enc == "":
		enc = bomEncoding
		if enc == "" {
			enc = UTF8
			if fallback != "" && !utf8.Valid(data) {
				enc = fallback
			}
		}
	case enc == UTF8 && bomEncoding == UTF8BOM:
		enc = UTF8BOM
	}
	if enc == bomEncoding {
		data = data[bomSize:]
	}
	if enc == UTF8 || enc == UTF8BOM {
		// Go's rune iteration supplies one replacement for each invalid byte.
		text := strings.Map(func(r rune) rune { return r }, string(data))
		return text, enc, nil
	}
	codec, _ := textCodec(enc)
	if codec == nil {
		return "", "", fmt.Errorf("%w: encoding %q", ErrUnsupported, enc)
	}
	decoded, err := codec.NewDecoder().Bytes(data)
	if err != nil {
		return "", "", fmt.Errorf("%w: decode %q: %w", ErrUnsupported, enc, err)
	}
	return string(decoded), enc, nil
}

func encodeText(text string, enc Encoding) ([]byte, error) {
	if !utf8.ValidString(text) {
		return nil, fmt.Errorf("%w: invalid UTF-8 input for %q", ErrUnsupported, enc)
	}
	switch enc {
	case UTF8:
		return []byte(text), nil
	case UTF8BOM:
		return append([]byte(utf8Signature), text...), nil
	}
	codec, bom := textCodec(enc)
	if codec == nil {
		return nil, fmt.Errorf("%w: encoding %q", ErrUnsupported, enc)
	}
	encoded, err := codec.NewEncoder().Bytes([]byte(text))
	if err != nil {
		return nil, fmt.Errorf("%w: encode %q: %w", ErrUnsupported, enc, err)
	}
	// The pinned GB18030 encoder maps some private-use characters to bytes
	// that decode as different characters. Reject such writes before saving.
	if enc == GB18030 {
		decoded, err := codec.NewDecoder().Bytes(encoded)
		if err != nil {
			return nil, fmt.Errorf("%w: verify %q: %w", ErrUnsupported, enc, err)
		}
		if string(decoded) != text {
			return nil, fmt.Errorf("%w: %q encoding changes characters", ErrUnsupported, enc)
		}
	}
	if bom != "" {
		return append([]byte(bom), encoded...), nil
	}
	return encoded, nil
}

func textCodec(enc Encoding) (encoding.Encoding, string) {
	switch enc {
	case UTF16LE:
		return unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM), utf16LESignature
	case UTF16BE:
		return unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM), utf16BESignature
	case GBK:
		return simplifiedchinese.GBK, ""
	case GB18030:
		return simplifiedchinese.GB18030, ""
	case Big5:
		return traditionalchinese.Big5, ""
	case ShiftJIS:
		return japanese.ShiftJIS, ""
	case Latin1:
		return charmap.ISO8859_1, ""
	default:
		return nil, ""
	}
}
