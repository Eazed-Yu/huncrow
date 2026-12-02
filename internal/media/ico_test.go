package media

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"

	"golang.org/x/image/tiff"
)

func TestDecodeICOSelectsLargestAndDeepest(t *testing.T) {
	small := pngICOFixture(t, 1, 1)
	indexed := dibICOFixture(icoFixture{width: 2, height: 2, depth: 8}, 1, []byte{
		0, 0, 255, 0, // palette
		0, 0, 0, 0, 0, 0, 0, 0, // XOR
		0, 0, 0, 0, 0, 0, 0, 0, // AND
	})
	unsupported := dibICOFixture(icoFixture{width: 2, height: 2, depth: 16}, 0, nil)
	bgra := dibICOFixture(icoFixture{width: 2, height: 2, depth: 32}, 0, []byte{
		0, 0, 255, 0, 255, 0, 0, 0, // bottom XOR
		0, 255, 0, 0, 0, 255, 255, 0, // top XOR
		0x80, 0, 0, 0, 0x40, 0, 0, 0, // bottom and top AND
	})
	ico := makeICOFixture(1, small, indexed, unsupported, bgra)
	cur := makeICOFixture(2, small, indexed, bgra)
	// The indexed cursor's hotspot uses a higher number than the BGRA cursor's.
	binary.LittleEndian.PutUint16(cur[6+16+6:], 1)
	// Physical payload order is independent of the order in the directory.
	first := bytes.Clone(ico[6:22])
	copy(ico[6:22], ico[54:70])
	copy(ico[54:70], first)

	for _, tt := range []struct {
		name string
		data []byte
	}{{"ico", ico}, {"cur", cur}} {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := DecodeICOConfig(bytes.NewReader(tt.data))
			if err != nil || cfg.Width != 2 || cfg.Height != 2 {
				t.Fatalf("DecodeICOConfig = %v, %v; want 2x2", cfg, err)
			}
			decoded, err := DecodeICO(bytes.NewReader(tt.data))
			if err != nil {
				t.Fatal(err)
			}
			checkICOPixels(t, decoded, []color.NRGBA{
				{G: 255, A: 255}, {R: 255, G: 255},
				{R: 255}, {B: 255, A: 255},
			})
		})
	}
}

func TestDecodeICODIBPixels(t *testing.T) {
	palette := []byte{0, 0, 255, 0, 255, 0, 0, 0}
	mask := []byte{0x40, 0, 0, 0}
	masked := []color.NRGBA{{R: 255, A: 255}, {B: 255}, {R: 255, A: 255}}
	tests := []struct {
		name    string
		depth   int
		colors  uint32
		payload []byte
		want    []color.NRGBA
	}{
		{"1 bit", 1, 2, append(bytes.Clone(palette), []byte{0x40, 0, 0, 0}...), masked},
		{"4 bit", 4, 2, append(bytes.Clone(palette), []byte{0x01, 0, 0, 0}...), masked},
		{"8 bit", 8, 2, append(bytes.Clone(palette), []byte{0, 1, 0, 0}...), masked},
		{"24 bit", 24, 0, []byte{0, 0, 255, 255, 0, 0, 0, 0, 255, 0, 0, 0}, masked},
		{"32 bit with alpha", 32, 0, []byte{0, 0, 255, 0, 255, 0, 0, 100, 0, 0, 255, 255},
			[]color.NRGBA{{R: 255}, {B: 255, A: 100}, {R: 255, A: 255}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := append(bytes.Clone(tt.payload), mask...)
			frame := dibICOFixture(icoFixture{width: 3, height: 1, depth: tt.depth}, tt.colors, payload)
			decoded, err := DecodeICO(bytes.NewReader(makeICOFixture(1, frame)))
			if err != nil {
				t.Fatal(err)
			}
			checkICOPixels(t, decoded, tt.want)
		})
	}
}

func TestICOConfigDoesNotDecodePixels(t *testing.T) {
	entry := pngICOFixture(t, 256, 1)
	entry.body = entry.body[:33] // signature and IHDR, without compressed pixels
	data := makeICOFixture(1, entry)
	cfg, err := DecodeICOConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 256 || cfg.Height != 1 {
		t.Fatalf("DecodeICOConfig = %v, %v; want 256x1", cfg, err)
	}
	if _, err := DecodeICO(bytes.NewReader(data)); err == nil {
		t.Fatal("DecodeICO accepted a PNG without pixels")
	}
}

func TestICORejectsMalformed(t *testing.T) {
	entry := pngICOFixture(t, 2, 2)
	small := pngICOFixture(t, 1, 1)
	data := makeICOFixture(1, entry, small)
	for _, tt := range []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"directory truncated", func(b []byte) []byte { return b[:26] }},
		{"unselected entry truncated", func(b []byte) []byte { return b[:len(b)-1] }},
		{"entry points into directory", func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[18:], 7)
			return b
		}},
		{"unselected entry length over limit", func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[30:], 0xffffffff)
			return b
		}},
		{"offset plus size overflows uint32", func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[18:], 0xffffffff)
			return b
		}},
		{"PNG dimensions differ from directory", func(b []byte) []byte { b[6] = 1; return b }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := tt.mutate(bytes.Clone(data))
			if _, err := DecodeICOConfig(bytes.NewReader(input)); err == nil {
				t.Error("DecodeICOConfig accepted malformed data")
			}
			if _, err := DecodeICO(bytes.NewReader(input)); err == nil {
				t.Error("DecodeICO accepted malformed data")
			}
		})
	}
	badIndex := dibICOFixture(icoFixture{width: 1, height: 1, depth: 8}, 1, []byte{
		0, 0, 255, 0, // one palette entry
		1, 0, 0, 0, // index past that entry
		0, 0, 0, 0,
	})
	if _, err := DecodeICO(bytes.NewReader(makeICOFixture(1, badIndex))); err == nil {
		t.Error("DecodeICO accepted an out-of-bounds palette index")
	}
}

func TestImageDecodeRegisteredMediaFormats(t *testing.T) {
	entry := pngICOFixture(t, 3, 2)
	entry.depth = 24
	smaller := dibICOFixture(icoFixture{width: 1, height: 1, depth: 32}, 0, []byte{0, 0, 255, 255})
	want := color.NRGBA{R: 41, G: 73, B: 125, A: 255}
	src := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	src.SetNRGBA(0, 0, want)
	var tif bytes.Buffer
	if err := tiff.Encode(&tif, src, nil); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		format string
		data   []byte
	}{{"ico", makeICOFixture(1, smaller, entry)}, {"cur", makeICOFixture(2, entry)}, {"tiff", tif.Bytes()}} {
		t.Run(tt.format, func(t *testing.T) {
			cfg, format, err := image.DecodeConfig(bytes.NewReader(tt.data))
			if err != nil || format != tt.format || cfg.Width != 3 || cfg.Height != 2 {
				t.Fatalf("image.DecodeConfig = %v, %q, %v; want 3x2 %s", cfg, format, err, tt.format)
			}
			decoded, format, err := image.Decode(bytes.NewReader(tt.data))
			if err != nil || format != tt.format {
				t.Fatalf("image.Decode format = %q, error = %v; want %q", format, err, tt.format)
			}
			if decoded.Bounds().Dx() != 3 || decoded.Bounds().Dy() != 2 {
				t.Errorf("image bounds = %v; want 3x2", decoded.Bounds())
			}
			if got := color.NRGBAModel.Convert(decoded.At(0, 0)); got != want {
				t.Errorf("pixel = %v; want %v", got, want)
			}
		})
	}
}

type icoFixture struct {
	width, height, depth int
	body                 []byte
}

func pngICOFixture(t *testing.T, width, height int) icoFixture {
	t.Helper()
	src := image.NewNRGBA(image.Rect(0, 0, width, height))
	src.SetNRGBA(0, 0, color.NRGBA{R: 41, G: 73, B: 125, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	return icoFixture{width: width, height: height, depth: 32, body: buf.Bytes()}
}

func dibICOFixture(entry icoFixture, colors uint32, body []byte) icoFixture {
	head := make([]byte, 40)
	le := binary.LittleEndian
	le.PutUint32(head, 40)
	le.PutUint32(head[4:], uint32(entry.width))
	le.PutUint32(head[8:], uint32(entry.height*2))
	le.PutUint16(head[12:], 1)
	le.PutUint16(head[14:], uint16(entry.depth))
	le.PutUint32(head[32:], colors)
	entry.body = append(head, body...)
	return entry
}

func makeICOFixture(kind uint16, entries ...icoFixture) []byte {
	out := make([]byte, 6+16*len(entries))
	le := binary.LittleEndian
	le.PutUint16(out[2:], kind)
	le.PutUint16(out[4:], uint16(len(entries)))
	for i, e := range entries {
		dir := out[6+16*i:]
		dir[0], dir[1] = byte(e.width), byte(e.height)
		if kind == 1 {
			le.PutUint16(dir[4:], 1)
			le.PutUint16(dir[6:], uint16(e.depth))
		}
		le.PutUint32(dir[8:], uint32(len(e.body)))
		le.PutUint32(dir[12:], uint32(len(out)))
		out = append(out, e.body...)
	}
	return out
}

func checkICOPixels(t *testing.T, decoded image.Image, want []color.NRGBA) {
	t.Helper()
	img, ok := decoded.(*image.NRGBA)
	if !ok {
		t.Fatalf("decoded type = %T; want *image.NRGBA", decoded)
	}
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	if width*height != len(want) {
		t.Fatalf("decoded %d pixels; want %d", width*height, len(want))
	}
	for i, c := range want {
		x, y := i%width, i/width
		if got := img.NRGBAAt(x, y); got != c {
			t.Errorf("pixel (%d, %d) = %v; want %v", x, y, got, c)
		}
	}
}
