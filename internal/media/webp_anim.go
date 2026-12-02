package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"time"

	"golang.org/x/image/webp"
)

const (
	webPAnimationFlag = 1 << 1
	webPAlphaFlag     = 1 << 4
	webPDisposeFlag   = 1 << 0
	webPNoBlendFlag   = 1 << 1
)

// WebPAnimation decodes WebP frames on demand and may only be used from one goroutine.
type WebPAnimation struct {
	bounds   image.Rectangle
	frames   []webPFrame
	duration time.Duration
	next     int
	canvas   *image.NRGBA
	drawn    image.Rectangle
}

type webPFrame struct {
	area      image.Rectangle
	alpha     webPChunk
	bitstream webPChunk
	delay     time.Duration
	flags     byte
}

// NewWebPAnimation parses a WebP file. A still WebP is treated as one frame
// with zero duration. The caller must leave data unmodified while decoding.
func NewWebPAnimation(data []byte) (*WebPAnimation, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return nil, errors.New("media: invalid WebP header")
	}
	size := uint64(binary.LittleEndian.Uint32(data[4:8]))
	if size < 4 || size > math.MaxUint32-9 || size%2 != 0 || size+8 > uint64(len(data)) {
		return nil, errors.New("media: invalid WebP RIFF size")
	}
	chunks := webPChunks(data[12 : size+8])
	for len(chunks) > 0 {
		start := chunks
		c, err := chunks.next()
		if err != nil {
			return nil, err
		}
		switch c.kind() {
		case "VP8X":
			return newExtendedWebP(c.payload(), chunks)
		case "ICCP", "ALPH", "VP8 ", "VP8L", "ANIM", "ANMF":
			return (&WebPAnimation{}).still(start, 0)
		}
	}
	return nil, errors.New("media: missing WebP image data")
}

func newExtendedWebP(p []byte, chunks webPChunks) (*WebPAnimation, error) {
	if len(p) != 10 {
		return nil, errors.New("media: invalid WebP VP8X header")
	}
	w, h := webPUint24(p[4:])+1, webPUint24(p[7:])+1
	area := uint64(w) * uint64(h)
	if area > math.MaxInt32 || area > math.MaxInt/4 {
		return nil, errors.New("media: WebP canvas is too large")
	}
	a := &WebPAnimation{bounds: image.Rect(0, 0, w, h)}
	if p[0]&webPAnimationFlag == 0 {
		return a.still(chunks, p[0])
	}
	if err := a.readFrames(chunks); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *WebPAnimation) still(chunks webPChunks, flags byte) (*WebPAnimation, error) {
	f, err := readWebPFrame(chunks, false)
	if err != nil {
		return nil, err
	}
	if !a.bounds.Empty() && f.area != a.bounds {
		return nil, errors.New("media: WebP bitstream dimensions differ from canvas")
	}
	if f.bitstream.kind() == "VP8 " && (f.alpha != nil) != (flags&webPAlphaFlag != 0) {
		return nil, errors.New("media: inconsistent WebP alpha flag")
	}
	f.flags = webPNoBlendFlag
	a.bounds = f.area
	a.frames = []webPFrame{f}
	return a, nil
}

func (a *WebPAnimation) readFrames(chunks webPChunks) error {
	seenANIM := false
	for len(chunks) > 0 {
		c, err := chunks.next()
		if err != nil {
			return err
		}
		switch c.kind() {
		case "ANIM":
			if seenANIM || len(c.payload()) != 6 {
				return errors.New("media: invalid WebP ANIM header")
			}
			// The background is a hint. Start with transparency and let the player control looping.
			seenANIM = true
		case "ANMF":
			if !seenANIM {
				return errors.New("media: WebP frame precedes ANIM header")
			}
			f, err := readWebPAnimationFrame(c.payload(), a.bounds)
			if err != nil {
				return fmt.Errorf("media: WebP frame %d: %w", len(a.frames)+1, err)
			}
			if f.delay > math.MaxInt64-a.duration {
				return errors.New("media: WebP animation duration overflows")
			}
			a.duration += f.delay
			a.frames = append(a.frames, f)
		case "VP8X", "ALPH", "VP8 ", "VP8L":
			return fmt.Errorf("media: unexpected WebP chunk %q", c.kind())
		}
	}
	if len(a.frames) == 0 {
		return errors.New("media: WebP animation contains no frames")
	}
	return nil
}

func readWebPAnimationFrame(p []byte, bounds image.Rectangle) (webPFrame, error) {
	if len(p) < 16 {
		return webPFrame{}, errors.New("truncated ANMF header")
	}
	x, y := 2*webPUint24(p), 2*webPUint24(p[3:])
	w, h := webPUint24(p[6:])+1, webPUint24(p[9:])+1
	area := image.Rect(x, y, x+w, y+h)
	if !area.In(bounds) {
		return webPFrame{}, errors.New("rectangle lies outside canvas")
	}
	f, err := readWebPFrame(p[16:], true)
	if err != nil {
		return webPFrame{}, err
	}
	if f.area.Size() != area.Size() {
		return webPFrame{}, errors.New("bitstream dimensions differ from ANMF header")
	}
	f.area, f.flags = area, p[15]
	f.delay = time.Duration(webPUint24(p[12:])) * time.Millisecond
	if f.delay <= 10*time.Millisecond {
		f.delay = 100 * time.Millisecond
	}
	return f, nil
}

func readWebPFrame(chunks webPChunks, insideANMF bool) (webPFrame, error) {
	var f webPFrame
	for len(chunks) > 0 {
		c, err := chunks.next()
		if err != nil {
			return webPFrame{}, err
		}
		switch c.kind() {
		case "ALPH":
			if f.alpha != nil || f.bitstream != nil {
				return webPFrame{}, errors.New("media: unexpected WebP ALPH chunk")
			}
			f.alpha = c
		case "VP8 ", "VP8L":
			if f.bitstream != nil || (c.kind() == "VP8L" && f.alpha != nil) {
				return webPFrame{}, errors.New("media: unexpected WebP bitstream chunk")
			}
			f.bitstream = c
		case "VP8X", "ANMF":
			return webPFrame{}, fmt.Errorf("media: unexpected WebP chunk %q", c.kind())
		case "ANIM", "ICCP", "EXIF", "XMP ":
			if insideANMF {
				return webPFrame{}, fmt.Errorf("media: unexpected WebP chunk %q inside ANMF", c.kind())
			}
		}
	}
	if f.bitstream == nil {
		return webPFrame{}, errors.New("media: missing WebP bitstream chunk")
	}
	// Omit VP8X here so DecodeConfig reads the actual bitstream dimensions.
	cfg, err := webp.DecodeConfig(f.reader(false))
	if err != nil {
		return webPFrame{}, fmt.Errorf("media: WebP bitstream header: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return webPFrame{}, errors.New("media: invalid WebP bitstream dimensions")
	}
	if f.alpha != nil && !validWebPAlpha(f.alpha.payload(), cfg.Width*cfg.Height) {
		return webPFrame{}, errors.New("media: invalid WebP ALPH data")
	}
	f.area = image.Rect(0, 0, cfg.Width, cfg.Height)
	return f, nil
}

func validWebPAlpha(p []byte, area int) bool {
	if len(p) < 2 {
		return false
	}
	compression := p[0] & 3
	return compression == 1 || (compression == 0 && len(p)-1 == area)
}

func (f webPFrame) reader(withAlpha bool) io.Reader {
	var header [30]byte
	copy(header[:], "RIFF\x00\x00\x00\x00WEBP")
	n := 12
	var alpha []byte
	if withAlpha && f.alpha != nil {
		copy(header[12:], "VP8X")
		header[16] = 10
		header[20] = webPAlphaFlag
		putWebPUint24(header[24:], f.area.Dx()-1)
		putWebPUint24(header[27:], f.area.Dy()-1)
		n, alpha = 30, f.alpha
	}
	binary.LittleEndian.PutUint32(header[4:8], uint32(n-8)+uint32(len(alpha))+uint32(len(f.bitstream)))
	return io.MultiReader(bytes.NewReader(header[:n]), bytes.NewReader(alpha), bytes.NewReader(f.bitstream))
}

// Size returns the canvas dimensions.
func (a *WebPAnimation) Size() (w, h int) { return a.bounds.Dx(), a.bounds.Dy() }

// Frames returns the frame count.
func (a *WebPAnimation) Frames() int { return len(a.frames) }

// Duration returns the sum of the frame durations.
func (a *WebPAnimation) Duration() time.Duration { return a.duration }

// Next returns the composed canvas and frame duration, or io.EOF at the end.
// The canvas is reused and can be read until the next call to Next or Rewind.
func (a *WebPAnimation) Next() (image.Image, time.Duration, error) {
	if a.next == len(a.frames) {
		return nil, 0, io.EOF
	}
	f := a.frames[a.next]
	img, err := webp.Decode(f.reader(true))
	if err != nil {
		return nil, 0, fmt.Errorf("media: decode WebP frame %d: %w", a.next+1, err)
	}
	if a.canvas == nil {
		a.canvas = image.NewNRGBA(a.bounds)
	}
	if a.next > 0 {
		prev := a.frames[a.next-1]
		if prev.flags&webPDisposeFlag != 0 {
			a.clear(prev.area)
		}
	}
	op := draw.Over
	if f.flags&webPNoBlendFlag != 0 {
		op = draw.Src
	}
	draw.Draw(a.canvas, f.area, img, img.Bounds().Min, op)
	a.drawn = a.drawn.Union(f.area)
	a.next++
	return a.canvas, f.delay, nil
}

// Rewind resets playback and clears the canvas to transparent.
func (a *WebPAnimation) Rewind() error {
	a.clear(a.drawn)
	a.drawn = image.Rectangle{}
	a.next = 0
	return nil
}

func (a *WebPAnimation) clear(r image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		offset := a.canvas.PixOffset(r.Min.X, y)
		clear(a.canvas.Pix[offset : offset+4*r.Dx()])
	}
}

type webPChunks []byte
type webPChunk []byte

func (r *webPChunks) next() (webPChunk, error) {
	p := *r
	if len(p) < 8 {
		return nil, errors.New("media: truncated WebP chunk header")
	}
	n := uint64(binary.LittleEndian.Uint32(p[4:8]))
	end := 8 + n + n%2
	if end > uint64(len(p)) || (n%2 != 0 && p[end-1] != 0) {
		return nil, fmt.Errorf("media: invalid WebP chunk length or padding for %q", p[:4])
	}
	*r = p[end:]
	return webPChunk(p[:end]), nil
}

func (c webPChunk) kind() string { return string(c[:4]) }

func (c webPChunk) payload() []byte {
	return c[8 : 8+int(binary.LittleEndian.Uint32(c[4:8]))]
}

func webPUint24(p []byte) int { return int(p[0]) | int(p[1])<<8 | int(p[2])<<16 }

func putWebPUint24(p []byte, n int) {
	p[0], p[1], p[2] = byte(n), byte(n>>8), byte(n>>16)
}
