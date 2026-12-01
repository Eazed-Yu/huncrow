// Package document decodes documents and loads, saves, and checks local files.
package document

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	defaultMaxSize      = 256 << 20
	defaultReadOnlyOver = 20 << 20
)

type Kind uint8

const (
	Text Kind = iota
	Binary
	Image
	TooLarge
)

type Encoding string

const (
	UTF8     Encoding = "utf-8"
	UTF8BOM  Encoding = "utf-8-bom"
	UTF16LE  Encoding = "utf-16le"
	UTF16BE  Encoding = "utf-16be"
	GBK      Encoding = "gbk"
	GB18030  Encoding = "gb18030"
	Big5     Encoding = "big5"
	ShiftJIS Encoding = "shift_jis"
	Latin1   Encoding = "latin1"
)

type EOL string

const (
	LF   EOL = "lf"
	CRLF EOL = "crlf"
)

// Indent describes the dominant indentation. Size zero means unknown.
type Indent struct {
	Tabs bool
	Size int
}

// Doc holds a loaded document. A Doc may only be mutated from one goroutine.
type Doc struct {
	Path     string
	Kind     Kind
	Text     string // LF-normalized for text and SVG documents.
	Data     []byte // Original bytes for images, nil for other kinds.
	Width    int    // Image width in pixels, zero if unknown.
	Height   int    // Image height in pixels, zero if unknown.
	Encoding Encoding
	EOL      EOL
	Indent   Indent
	ReadOnly bool
	Lossy    bool // Text contains substitutions for undecodable bytes.
	Stamp    Stamp
}

type LoadOptions struct {
	Encoding     Encoding // Empty to detect the encoding automatically.
	Fallback     Encoding // Used if there is no BOM and the bytes are invalid UTF-8.
	MaxSize      int64    // Zero uses the 256 MiB default.
	ReadOnlyOver int64    // Zero uses the 20 MiB default.
}

var (
	ErrConflict    = errors.New("document: file changed on disk")
	ErrUnsupported = errors.New("document: unsupported encoding")
	ErrNotText     = errors.New("document: not a text file")
	ErrReadOnly    = errors.New("document: read-only file")
	ErrLossy       = errors.New("document: reopen with an encoding that decodes the original bytes")
)

// Load reads a regular file, identifies its kind and decodes text when present.
func Load(path string, o LoadOptions) (*Doc, error) {
	return loadFile(path, o, func(limit int64) ([]byte, fs.FileInfo, error) { return readDocument(path, limit) },
		func(mode fs.FileMode) (bool, error) { return readOnlyFile(path, mode) })
}

func loadFile(path string, o LoadOptions, read func(int64) ([]byte, fs.FileInfo, error), readOnlyCheck func(fs.FileMode) (bool, error)) (*Doc, error) {
	o, err := normalizeLoadOptions(o)
	if err != nil {
		return nil, err
	}
	data, info, err := read(o.MaxSize)
	if err != nil {
		return nil, err
	}
	stamp := metadataStamp(info)
	size := int64(len(data))
	if stamp.Size > o.MaxSize || size > o.MaxSize {
		return &Doc{Path: path, Kind: TooLarge, ReadOnly: true, Stamp: stamp}, nil
	}
	stamp.Size = size
	stamp.Sum = sha256.Sum256(data)
	readOnly := size > o.ReadOnlyOver
	if !readOnly {
		readOnly, err = readOnlyCheck(info.Mode())
		if err != nil {
			return nil, err
		}
	}
	doc, err := decodeDocument(path, data, o)
	if err != nil {
		return nil, err
	}
	stamp.lossy = doc.Lossy
	doc.Path, doc.Stamp, doc.ReadOnly = path, stamp, readOnly
	return doc, nil
}

// Decode identifies and decodes an in-memory document using the extension in name.
// Path and Stamp are zero values. Images retain an independent copy of data.
func Decode(name string, data []byte, o LoadOptions) (*Doc, error) {
	o, err := normalizeLoadOptions(o)
	if err != nil {
		return nil, err
	}
	size := int64(len(data))
	if size > o.MaxSize {
		return &Doc{Kind: TooLarge, ReadOnly: true}, nil
	}
	doc, err := decodeDocument(name, data, o)
	if err != nil {
		return nil, err
	}
	doc.ReadOnly = size > o.ReadOnlyOver
	doc.Data = bytes.Clone(doc.Data)
	return doc, nil
}

func normalizeLoadOptions(o LoadOptions) (LoadOptions, error) {
	if o.MaxSize < 0 || o.ReadOnlyOver < 0 {
		return LoadOptions{}, fmt.Errorf("document: negative size limit (MaxSize %d, ReadOnlyOver %d)", o.MaxSize, o.ReadOnlyOver)
	}
	if o.MaxSize == 0 {
		o.MaxSize = defaultMaxSize
	}
	if o.ReadOnlyOver == 0 {
		o.ReadOnlyOver = defaultReadOnlyOver
	}
	return o, nil
}

func decodeDocument(name string, data []byte, o LoadOptions) (*Doc, error) {
	doc := &Doc{Kind: detectKind(name, data)}
	ext := strings.ToLower(filepath.Ext(name))
	if doc.Kind == Text || (doc.Kind == Image && ext == ".svg") {
		decoded, encoding, lossy, err := decodeText(data, o.Encoding, o.Fallback)
		if err != nil {
			return nil, err
		}
		doc.Encoding, doc.Lossy = encoding, lossy
		doc.Text, doc.EOL = normalizeEOL(decoded)
		doc.Indent = detectIndent(doc.Text)
	}
	if doc.Kind == Image {
		doc.Data = data
		if ext == ".svg" {
			doc.Width, doc.Height = svgDimensions(doc.Text)
		} else {
			doc.Width, doc.Height = rasterDimensions(ext, data)
		}
	}
	return doc, nil
}

func readDocument(path string, limit int64) (_ []byte, _ fs.FileInfo, err error) {
	file, info, err := openDocument(path, limit)
	if file == nil {
		return nil, info, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	return readLimited(file, info, limit)
}

// openDocument skips opening files already known to exceed limit.
func openDocument(path string, limit int64) (*os.File, fs.FileInfo, error) {
	info, err := regularFileInfo(path)
	if err != nil || info.Size() > limit {
		return nil, info, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	info, err = file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = &fs.PathError{Op: "open", Path: path, Err: ErrNotText}
	}
	if err != nil {
		return nil, nil, errors.Join(err, file.Close())
	}
	return file, info, nil
}

func readLimited(file *os.File, info fs.FileInfo, limit int64) ([]byte, fs.FileInfo, error) {
	if info.Size() > limit {
		return nil, info, nil
	}
	// Read one extra byte to detect growth past the limit after stat.
	readLimit := limit
	if limit < math.MaxInt64 {
		readLimit++
	}
	data, err := io.ReadAll(io.LimitReader(file, readLimit))
	if err == nil && int64(len(data)) > limit {
		info, err = file.Stat()
	}
	return data, info, err
}

func readOnlyFile(path string, mode fs.FileMode) (bool, error) {
	if mode.Perm()&0o222 == 0 {
		return true, nil
	}
	// Opening without create, truncate, or a write checks access without changing the bytes.
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, file.Close()
}
