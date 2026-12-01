package document

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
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

func decodeText(data []byte, requested, fallback Encoding) (string, Encoding, bool, error) {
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
		if utf8.Valid(data) {
			return string(data), enc, false, nil
		}
		// Go's rune iteration supplies one replacement for each invalid byte.
		text := strings.Map(func(r rune) rune { return r }, string(data))
		return text, enc, true, nil
	}
	codec, _ := textCodec(enc)
	if codec == nil {
		return "", "", false, fmt.Errorf("%w: encoding %q", ErrUnsupported, enc)
	}
	decoded, err := codec.NewDecoder().Bytes(data)
	if err != nil {
		return "", "", false, fmt.Errorf("%w: decode %q: %w", ErrUnsupported, enc, err)
	}
	return string(decoded), enc, hasSubstitutions(data, decoded, enc, codec), nil
}

// Some codecs can encode a literal replacement character. Check the source
// bytes consumed for each occurrence, since other characters can have aliases.
func hasSubstitutions(data, decoded []byte, enc Encoding, codec encoding.Encoding) bool {
	replacement := []byte("\uFFFD")
	if !bytes.Contains(decoded, replacement) {
		return false
	}
	var literal []byte
	switch enc {
	case UTF16LE:
		literal = []byte{0xfd, 0xff}
	case UTF16BE:
		literal = []byte{0xff, 0xfd}
	case GB18030:
		literal = []byte{0x84, 0x31, 0xa4, 0x37}
	default:
		return true
	}
	decoder := codec.NewDecoder()
	var runeBuffer [utf8.UTFMax]byte
	var prefix []byte
	for {
		i := bytes.Index(decoded, replacement)
		if i < 0 {
			return false
		}
		if i > 0 {
			if cap(prefix) < i {
				prefix = make([]byte, i)
			}
			n, used, err := decoder.Transform(prefix[:i], data, true)
			if n != i || !errors.Is(err, transform.ErrShortDst) {
				return true
			}
			data = data[used:]
		}
		n, used, _ := decoder.Transform(runeBuffer[:len(replacement)], data, true)
		if n != len(replacement) || !bytes.Equal(data[:used], literal) {
			return true
		}
		data, decoded = data[used:], decoded[i+len(replacement):]
	}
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
	// Some encoder mappings are asymmetric, including GB18030 private use.
	decoded, err := codec.NewDecoder().Bytes(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: verify %q: %w", ErrUnsupported, enc, err)
	}
	if string(decoded) != text {
		return nil, fmt.Errorf("%w: %q encoding changes characters", ErrUnsupported, enc)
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
