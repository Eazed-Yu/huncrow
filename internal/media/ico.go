package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"

	_ "golang.org/x/image/tiff"
)

const (
	icoHeaderSize = 6
	icoEntrySize  = 16
	maxICOEntries = 1024
	maxICOBytes   = 32 << 20
)

func init() {
	image.RegisterFormat("ico", "\x00\x00\x01\x00", DecodeICO, DecodeICOConfig)
	image.RegisterFormat("cur", "\x00\x00\x02\x00", DecodeICO, DecodeICOConfig)
}

// DecodeICO decodes the largest entry of an ICO or CUR file, preferring higher
// bit depth when entries have the same dimensions.
func DecodeICO(r io.Reader) (image.Image, error) {
	frame, err := readICO(r)
	if err != nil {
		return nil, err
	}
	if frame.png == nil {
		return decodeDIB(frame)
	}
	img, err := png.Decode(bytes.NewReader(frame.png))
	if err != nil {
		return nil, fmt.Errorf("media: decode ICO PNG: %w", err)
	}
	if rgba, ok := img.(*image.NRGBA); ok {
		return rgba, nil
	}
	rgba := image.NewNRGBA(img.Bounds())
	draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Src)
	return rgba, nil
}

// DecodeICOConfig reads the dimensions of the selected entry without decoding
// pixels.
func DecodeICOConfig(r io.Reader) (image.Config, error) {
	frame, err := readICO(r)
	if err != nil {
		return image.Config{}, err
	}
	return image.Config{ColorModel: color.NRGBAModel, Width: frame.width, Height: frame.height}, nil
}

type icoEntry struct {
	width, height int
	offset, size  int
	bitCount      int // zero when unspecified or a CUR directory entry
}

type icoFrame struct {
	icoEntry
	depth int
	png   []byte
	dib   icoDIB
}

func readICO(r io.Reader) (icoFrame, error) {
	entries, start, end, err := readICODirectory(r)
	if err != nil {
		return icoFrame{}, err
	}
	// Directory offsets can be out of order or shared. Read only through the
	// last referenced byte, with the size limit checked before buffering.
	data, err := io.ReadAll(io.LimitReader(r, int64(end-start)))
	if err != nil {
		return icoFrame{}, fmt.Errorf("media: read ICO entries: %w", err)
	}
	if len(data) != end-start {
		return icoFrame{}, fmt.Errorf("media: read ICO entries: %w", io.ErrUnexpectedEOF)
	}
	largest := entries[0]
	for _, entry := range entries[1:] {
		if entry.width*entry.height > largest.width*largest.height {
			largest = entry
		}
	}
	best := largest
	bestDepth := -1
	for i, entry := range entries {
		if entry.width != largest.width || entry.height != largest.height {
			continue
		}
		depth := entry.bitCount
		if depth == 0 {
			offset := entry.offset - start
			depth, err = icoPayloadDepth(data[offset : offset+entry.size])
			if err != nil {
				return icoFrame{}, fmt.Errorf("media: ICO entry %d: %w", i, err)
			}
		}
		if depth > bestDepth {
			best, bestDepth = entry, depth
		}
	}
	offset := best.offset - start
	frame, err := readICOFrame(best, data[offset:offset+best.size])
	if err != nil {
		return icoFrame{}, fmt.Errorf("media: select ICO entry: %w", err)
	}
	return frame, nil
}

func readICODirectory(r io.Reader) ([]icoEntry, int, int, error) {
	var header [icoHeaderSize]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, 0, 0, fmt.Errorf("media: read ICO header: %w", err)
	}
	kind := binary.LittleEndian.Uint16(header[2:])
	count := int(binary.LittleEndian.Uint16(header[4:]))
	if header[0] != 0 || header[1] != 0 || kind != 1 && kind != 2 || count == 0 || count > maxICOEntries {
		return nil, 0, 0, fmt.Errorf("media: invalid ICO directory header")
	}

	start := icoHeaderSize + count*icoEntrySize
	entries := make([]icoEntry, count)
	var raw [icoEntrySize]byte
	end := start
	for i := range entries {
		if _, err := io.ReadFull(r, raw[:]); err != nil {
			return nil, 0, 0, fmt.Errorf("media: read ICO directory entry %d: %w", i, err)
		}
		offset := int64(binary.LittleEndian.Uint32(raw[12:]))
		size := int64(binary.LittleEndian.Uint32(raw[8:]))
		if offset < int64(start) || size == 0 || offset+size > maxICOBytes {
			return nil, 0, 0, fmt.Errorf("media: invalid ICO entry %d bounds", i)
		}
		entry := icoEntry{
			width: icoDimension(raw[0]), height: icoDimension(raw[1]),
			offset: int(offset), size: int(size),
		}
		if kind == 1 {
			entry.bitCount = int(binary.LittleEndian.Uint16(raw[6:]))
		}
		entries[i] = entry
		end = max(end, int(offset+size))
	}
	return entries, start, end, nil
}

func icoDimension(value byte) int {
	if value == 0 {
		return 256
	}
	return int(value)
}

func icoPayloadDepth(data []byte) (int, error) {
	if !bytes.HasPrefix(data, []byte("\x89PNG")) {
		if len(data) < 16 {
			return 0, fmt.Errorf("truncated DIB bit depth")
		}
		return int(binary.LittleEndian.Uint16(data[14:])), nil
	}
	if !hasICOPNGHeader(data) {
		return 0, fmt.Errorf("invalid PNG IHDR")
	}
	// IHDR gives bit depth per channel. The directory uses these bytes for
	// cursor hot spots and may leave the icon bit depth unset.
	channels := 1
	switch data[25] {
	case 2: // RGB
		channels = 3
	case 4: // grayscale and alpha
		channels = 2
	case 6: // RGBA
		channels = 4
	}
	return int(data[24]) * channels, nil
}

func hasICOPNGHeader(data []byte) bool {
	return len(data) >= 33 && string(data[12:16]) == "IHDR"
}

func readICOFrame(entry icoEntry, data []byte) (icoFrame, error) {
	if !bytes.HasPrefix(data, []byte("\x89PNG")) {
		dib, depth, err := readDIB(entry, data)
		return icoFrame{icoEntry: entry, depth: depth, dib: dib}, err
	}
	if !hasICOPNGHeader(data) {
		return icoFrame{}, fmt.Errorf("invalid PNG IHDR")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return icoFrame{}, fmt.Errorf("read PNG config: %w", err)
	}
	if cfg.Width != entry.width || cfg.Height != entry.height {
		return icoFrame{}, fmt.Errorf("PNG dimensions do not match directory")
	}
	return icoFrame{icoEntry: entry, png: data}, nil
}

type icoDIB struct {
	palette, xor, and    []byte
	xorStride, andStride int
}

func readDIB(entry icoEntry, data []byte) (icoDIB, int, error) {
	const infoHeaderSize = 40
	if len(data) < infoHeaderSize {
		return icoDIB{}, 0, fmt.Errorf("truncated DIB header")
	}
	headerSize := int64(binary.LittleEndian.Uint32(data))
	width := int32(binary.LittleEndian.Uint32(data[4:]))
	height := int32(binary.LittleEndian.Uint32(data[8:]))
	if headerSize < infoHeaderSize || width != int32(entry.width) || height != int32(2*entry.height) {
		return icoDIB{}, 0, fmt.Errorf("invalid DIB header or dimensions")
	}
	if binary.LittleEndian.Uint16(data[12:]) != 1 || binary.LittleEndian.Uint32(data[16:]) != 0 {
		return icoDIB{}, 0, fmt.Errorf("unsupported DIB planes or compression")
	}
	depth := int(binary.LittleEndian.Uint16(data[14:]))
	switch depth {
	case 1, 4, 8, 24, 32:
	default:
		return icoDIB{}, 0, fmt.Errorf("unsupported DIB bit depth %d", depth)
	}
	paletteSize := int64(binary.LittleEndian.Uint32(data[32:]))
	if depth <= 8 {
		if paletteSize == 0 {
			paletteSize = 1 << depth
		}
		if paletteSize > 1<<depth {
			return icoDIB{}, 0, fmt.Errorf("invalid DIB palette size")
		}
	}

	xorStride := (entry.width*depth + 31) / 32 * 4
	andStride := (entry.width + 31) / 32 * 4
	xorStart := headerSize + 4*paletteSize
	andStart := xorStart + int64(xorStride*entry.height)
	andEnd := andStart + int64(andStride*entry.height)
	size := int64(len(data))
	if andEnd > size && (depth != 32 || andStart != size) {
		return icoDIB{}, 0, fmt.Errorf("truncated DIB pixels or AND mask")
	}
	return icoDIB{
		palette: data[headerSize:xorStart], xor: data[xorStart:andStart], and: data[andStart:min(andEnd, size)],
		xorStride: xorStride, andStride: andStride,
	}, depth, nil
}

func decodeDIB(frame icoFrame) (*image.NRGBA, error) {
	dib := frame.dib
	img := image.NewNRGBA(image.Rect(0, 0, frame.width, frame.height))
	hasAlpha := false
	for y := range frame.height {
		row := dib.xor[(frame.height-1-y)*dib.xorStride:]
		for x := range frame.width {
			c, err := dibPixel(row, dib.palette, x, frame.depth)
			if err != nil {
				return nil, err
			}
			hasAlpha = hasAlpha || c.A != 0
			img.SetNRGBA(x, y, c)
		}
	}
	if frame.depth != 32 || !hasAlpha {
		if len(dib.and) == 0 {
			return nil, fmt.Errorf("media: missing DIB AND mask for zero alpha channel")
		}
		applyDIBMask(img, dib.and, dib.andStride)
	}
	return img, nil
}

func dibPixel(row, palette []byte, x, depth int) (color.NRGBA, error) {
	if depth <= 8 {
		bit := x * depth
		index := int(row[bit/8]>>uint(8-depth-bit%8)&byte((1<<depth)-1)) * 4
		if index >= len(palette) {
			return color.NRGBA{}, fmt.Errorf("media: invalid DIB palette index %d", index/4)
		}
		return color.NRGBA{R: palette[index+2], G: palette[index+1], B: palette[index], A: 255}, nil
	}
	i := x * (depth / 8)
	c := color.NRGBA{R: row[i+2], G: row[i+1], B: row[i], A: 255}
	if depth == 32 {
		c.A = row[i+3]
	}
	return c, nil
}

func applyDIBMask(img *image.NRGBA, mask []byte, stride int) {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	for y := range height {
		row := mask[(height-1-y)*stride:]
		for x := range width {
			alpha := byte(255)
			if row[x/8]&(0x80>>uint(x%8)) != 0 {
				alpha = 0
			}
			img.Pix[img.PixOffset(x, y)+3] = alpha
		}
	}
}
