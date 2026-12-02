package media

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"io"
	"testing"
	"time"
)

// These original 1×1 payloads were encoded from solid-color pixels with
// cwebp 1.6.0 (-lossless -exact for VP8L, -q 100 -alpha_method 0 for VP8).
// The test builds all RIFF, VP8X, ANIM and ANMF headers around the payloads.
const (
	webpTestRed       = "2f000000000710fd8ffe0722a2ff01"
	webpTestHalfGreen = "2f0000001007d0ff88020622a2ff01"
	webpTestBlue      = "2f000000000710d1fffe0722a2ff01"
	webpTestClear     = "2f00000010071011118888fe07"
	webpTestGrayVP8   = "3001009d012a0100010000000025a400037000feedc70000"
	// VP8L payload for green=128 with the 5-byte size header replaced by the ALPH compression flag.
	webpTestCompressedAlpha = "010750c088fe0722a2ff01"
)

func TestWebPAnimationComposition(t *testing.T) {
	base, corner := image.Rect(0, 0, 1, 1), image.Rect(2, 2, 3, 3)
	red := webpTestBitstream(t, "VP8L", webpTestRed)
	green := webpTestBitstream(t, "VP8L", webpTestHalfGreen)
	blue := webpTestBitstream(t, "VP8L", webpTestBlue)
	transparent := webpTestBitstream(t, "VP8L", webpTestClear)
	data := webpTestRIFF(
		webpTestVP8X(3, 3, 0x12), webpTestANIM(),
		webpTestFrame(base, 0, 0, red),
		webpTestFrame(base, 10, 0, green),
		webpTestFrame(base, 11, 3, green),
		webpTestFrame(corner, 257, 2, blue),
		webpTestFrame(corner, 20, 0, transparent, webpTestChunk("TEST", []byte{1})),
		webpTestChunk("TEST", []byte{2}),
	)
	// Bytes past the declared RIFF size are allowed and ignored.
	data = append(data, 1, 2, 3)
	anim, err := NewWebPAnimation(data)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := anim.Size(); w != 3 || h != 3 {
		t.Fatalf("Size() = %dx%d, want 3x3", w, h)
	}
	if anim.Frames() != 5 || anim.Duration() != 488*time.Millisecond {
		t.Fatalf("got %d frames over %v, want 5 frames over 488ms", anim.Frames(), anim.Duration())
	}
	want := []struct {
		delayMS      int
		base, corner color.NRGBA
	}{
		{100, color.NRGBA{R: 255, A: 255}, color.NRGBA{}},
		{100, color.NRGBA{R: 127, G: 128, A: 255}, color.NRGBA{}},
		{11, color.NRGBA{G: 255, A: 128}, color.NRGBA{}},
		{257, color.NRGBA{}, color.NRGBA{B: 255, A: 255}},
		{20, color.NRGBA{}, color.NRGBA{B: 255, A: 255}},
	}
	var canvas *image.NRGBA
	var first []byte
	for i, frame := range want {
		got, delay := webpTestNext(t, anim)
		if canvas == nil {
			canvas = got
			first = bytes.Clone(got.Pix)
		}
		if got != canvas || got.Bounds() != image.Rect(0, 0, 3, 3) {
			t.Fatalf("frame %d did not reuse the complete canvas", i)
		}
		if delay != time.Duration(frame.delayMS)*time.Millisecond {
			t.Fatalf("frame %d duration = %v, want %dms", i, delay, frame.delayMS)
		}
		if a, b := got.NRGBAAt(0, 0), got.NRGBAAt(2, 2); a != frame.base || b != frame.corner {
			t.Fatalf("frame %d base/corner = %v / %v, want %v / %v", i, a, b, frame.base, frame.corner)
		}
		if pixel := got.NRGBAAt(1, 1); pixel != (color.NRGBA{}) {
			t.Fatalf("frame %d untouched pixel = %v, want transparency", i, pixel)
		}
	}
	if _, _, err := anim.Next(); err != io.EOF {
		t.Fatalf("Next() after last frame = %v, want io.EOF", err)
	}
	if err := anim.Rewind(); err != nil {
		t.Fatal(err)
	}
	got, delay := webpTestNext(t, anim)
	if !bytes.Equal(got.Pix, first) || delay != 100*time.Millisecond {
		t.Fatalf("first frame after Rewind() differs: pixels %v, delay %v", got.Pix, delay)
	}
}

func TestWebPStillAndLossyAlpha(t *testing.T) {
	const alpha = 128
	gray := webpTestBitstream(t, "VP8 ", webpTestGrayVP8)
	grayAlpha := webpTestChunk("ALPH", []byte{0, alpha})
	compressedAlpha := webpTestBitstream(t, "ALPH", webpTestCompressedAlpha)
	red := webpTestBitstream(t, "VP8L", webpTestRed)
	for _, tc := range []struct {
		name  string
		data  []byte
		alpha uint8
		delay time.Duration
	}{
		{"VP8", webpTestRIFF(gray), 255, 0},
		{"VP8L", webpTestRIFF(red), 255, 0},
		{"VP8X", webpTestRIFF(webpTestVP8X(1, 1, 0), red), 255, 0},
		{"VP8X with leading metadata", webpTestRIFF(webpTestChunk("EXIF", []byte{1}), webpTestVP8X(1, 1, 0),
			webpTestANIM(), red), 255, 0},
		{"VP8X with ALPH", webpTestRIFF(webpTestVP8X(1, 1, 0x10), grayAlpha, gray), alpha, 0},
		{"animated ALPH", webpTestRIFF(webpTestVP8X(1, 1, 0x12), webpTestANIM(),
			webpTestFrame(image.Rect(0, 0, 1, 1), 20, 2, grayAlpha, gray)), alpha, 20 * time.Millisecond},
		{"animated compressed ALPH", webpTestRIFF(webpTestVP8X(1, 1, 0x12), webpTestANIM(),
			webpTestFrame(image.Rect(0, 0, 1, 1), 20, 2, compressedAlpha, gray)), alpha, 20 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			anim, err := NewWebPAnimation(tc.data)
			if err != nil {
				t.Fatal(err)
			}
			if w, h := anim.Size(); w != 1 || h != 1 || anim.Frames() != 1 || anim.Duration() != tc.delay {
				t.Fatalf("got %dx%d, %d frames, %v total", w, h, anim.Frames(), anim.Duration())
			}
			pic, delay := webpTestNext(t, anim)
			if a := pic.NRGBAAt(0, 0).A; a != tc.alpha || delay != tc.delay {
				t.Fatalf("got alpha %d and duration %v, want %d and %v", a, delay, tc.alpha, tc.delay)
			}
			if _, _, err := anim.Next(); err != io.EOF {
				t.Fatalf("Next() = %v, want io.EOF", err)
			}
		})
	}
}

func TestWebPRejectsMalformedContainer(t *testing.T) {
	rect := image.Rect(0, 0, 1, 1)
	red := webpTestBitstream(t, "VP8L", webpTestRed)
	gray := webpTestBitstream(t, "VP8 ", webpTestGrayVP8)
	badPadding := bytes.Clone(red)
	badPadding[len(badPadding)-1] = 1
	frame := webpTestFrame(rect, 100, 0, red)
	header := webpTestVP8X(3, 3, 2)
	anim := webpTestANIM()
	valid := webpTestRIFF(header, anim, frame)
	for end := range len(valid) {
		if _, err := NewWebPAnimation(valid[:end]); err == nil {
			t.Fatalf("accepted prefix of %d/%d bytes", end, len(valid))
		}
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"short VP8X", webpTestRIFF(webpTestChunk("VP8X", []byte{2}), anim, frame)},
		{"oversized canvas", webpTestRIFF(webpTestVP8X(1<<24, 128, 2), anim, frame)},
		{"missing ANIM", webpTestRIFF(header, frame)},
		{"short ANIM", webpTestRIFF(header, webpTestChunk("ANIM", []byte{1}), frame)},
		{"duplicate ANIM", webpTestRIFF(header, anim, frame, anim)},
		{"no frames", webpTestRIFF(header, anim)},
		{"short ANMF", webpTestRIFF(header, anim, webpTestChunk("ANMF", []byte{0}))},
		{"missing bitstream", webpTestRIFF(header, anim, webpTestFrame(rect, 100, 0))},
		{"duplicate bitstream", webpTestRIFF(header, anim, webpTestFrame(rect, 100, 0, red, red))},
		{"nested ANMF", webpTestRIFF(header, anim, webpTestFrame(rect, 100, 0, red, frame))},
		{"nested ANIM", webpTestRIFF(header, anim, webpTestFrame(rect, 100, 0, red, anim))},
		{"bad padding", webpTestRIFF(header, anim, webpTestFrame(rect, 100, 0, badPadding))},
		{"short frame chunk data", webpTestRIFF(header, anim, webpTestFrame(rect, 100, 0, red[:len(red)-2]))},
		{"outside canvas", webpTestRIFF(header, anim, webpTestFrame(image.Rect(4, 0, 5, 1), 20, 0, red))},
		{"wrong VP8L size", webpTestRIFF(header, anim, webpTestFrame(image.Rect(0, 0, 2, 1), 20, 0, red))},
		{"wrong VP8 size", webpTestRIFF(header, anim, webpTestFrame(image.Rect(0, 0, 1, 2), 20, 0, gray))},
		{"wrong still VP8X size", webpTestRIFF(webpTestVP8X(3, 3, 0), red)},
		{"ALPH with VP8L", webpTestRIFF(header, anim, webpTestFrame(rect, 100, 0, webpTestChunk("ALPH", []byte{0, 128}), red))},
		{"wrong ALPH length", webpTestRIFF(header, anim, webpTestFrame(rect, 100, 0, webpTestChunk("ALPH", []byte{0, 128, 128}), gray))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewWebPAnimation(tc.data); err == nil {
				t.Fatal("NewWebPAnimation accepted malformed data")
			}
		})
	}
}

func TestWebPAnimationDecodesPixelsOnDemand(t *testing.T) {
	rect := image.Rect(0, 0, 1, 1)
	red := webpTestBitstream(t, "VP8L", webpTestRed)
	bad := webpTestBitstream(t, "VP8L", webpTestRed[:10]) // Complete VP8L header, missing pixel data.
	anim, err := NewWebPAnimation(webpTestRIFF(webpTestVP8X(3, 1, 2), webpTestANIM(),
		webpTestFrame(rect, 20, 1, red), webpTestFrame(rect, 20, 0, bad)))
	if err != nil {
		t.Fatal(err)
	}
	first, _ := webpTestNext(t, anim)
	for range 2 {
		if _, _, err := anim.Next(); err == nil || errors.Is(err, io.EOF) {
			t.Fatalf("Next() = %v, want a frame decode error", err)
		}
		if pixel := first.NRGBAAt(0, 0); pixel != (color.NRGBA{R: 255, A: 255}) {
			t.Fatalf("failed decode changed previous frame to %v", pixel)
		}
	}
}

func TestWebPAcceptsLargeCanvasWithoutAllocatingPixels(t *testing.T) {
	red := webpTestBitstream(t, "VP8L", webpTestRed)
	anim, err := NewWebPAnimation(webpTestRIFF(webpTestVP8X(1<<24, 31, 2), webpTestANIM(),
		webpTestFrame(image.Rect(0, 0, 1, 1), 100, 0, red)))
	if err != nil {
		t.Fatal(err)
	}
	if w, h := anim.Size(); w != 1<<24 || h != 31 || anim.canvas != nil {
		t.Fatalf("metadata opened with size %dx%d and canvas allocated=%t", w, h, anim.canvas != nil)
	}
	if err := anim.Rewind(); err != nil {
		t.Fatal(err)
	}
}

func webpTestNext(t *testing.T, a *WebPAnimation) (*image.NRGBA, time.Duration) {
	t.Helper()
	img, delay, err := a.Next()
	if err != nil {
		t.Fatal(err)
	}
	canvas, ok := img.(*image.NRGBA)
	if !ok {
		t.Fatalf("Next() image type = %T, want *image.NRGBA", img)
	}
	return canvas, delay
}

func webpTestBitstream(t *testing.T, kind, payload string) []byte {
	t.Helper()
	p, err := hex.DecodeString(payload)
	if err != nil {
		t.Fatal(err)
	}
	return webpTestChunk(kind, p)
}

func webpTestChunk(kind string, payload []byte) []byte {
	chunk := binary.LittleEndian.AppendUint32([]byte(kind), uint32(len(payload)))
	chunk = append(chunk, payload...)
	if len(payload)%2 != 0 {
		chunk = append(chunk, 0)
	}
	return chunk
}

func webpTestRIFF(chunks ...[]byte) []byte {
	data := append([]byte("RIFF\x00\x00\x00\x00WEBP"), bytes.Join(chunks, nil)...)
	binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)-8))
	return data
}

func webpTestVP8X(w, h int, flags byte) []byte {
	p := append([]byte{flags, 0, 0, 0}, webpTest24(w-1, h-1)...)
	return webpTestChunk("VP8X", p)
}

func webpTestANIM() []byte { return webpTestChunk("ANIM", []byte{255, 0, 255, 255, 3, 0}) }

func webpTestFrame(r image.Rectangle, ms int, flags byte, chunks ...[]byte) []byte {
	p := append(webpTest24(r.Min.X/2, r.Min.Y/2, r.Dx()-1, r.Dy()-1, ms), flags)
	return webpTestChunk("ANMF", append(p, bytes.Join(chunks, nil)...))
}

func webpTest24(values ...int) []byte {
	var data []byte
	for _, n := range values {
		start := len(data)
		data = binary.LittleEndian.AppendUint32(data, uint32(n))[:start+3]
	}
	return data
}
