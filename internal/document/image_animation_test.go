package document

import (
	"encoding/binary"
	"hash/crc32"
	"testing"
)

func TestLoadGIFAnimation(t *testing.T) {
	const header = "GIF89a\x01\x00\x01\x00\x80\x00\x00"
	const palette = "\x2c\x00\x00\xff\xff\xff"
	const comment = "\x21\xfe\x02\x2c\x2c\x01\x2c\x00"
	const graphicControl = "\x21\xf9\x04\x00\x01\x00\x00\x00"
	const descriptor = "\x2c\x00\x00\x00\x00\x01\x00\x01\x00\x00"
	const pixels = "\x02\x02\x44\x01\x00"
	localDescriptor := descriptor[:9] + "\x80"
	firstFrame := header + palette + comment + localDescriptor + palette + pixels
	for _, tc := range []struct {
		name, data string
		animated   bool
	}{
		{"single.gif", firstFrame + "\x3b", false},
		{"multiple.gif", firstFrame + graphicControl + descriptor + pixels + "\x3b", true},
		{"after-trailer.gif", firstFrame + "\x3b" + descriptor + pixels, false},
		{"short-second-descriptor.gif", firstFrame + descriptor[:9], false},
		{"complete-second-descriptor.gif", firstFrame + descriptor, true},
		{"oversize-extension.gif", firstFrame + "\x21\xfe\xff" + descriptor, false},
		{"oversize-image-sub-block.gif", header + palette + localDescriptor + palette + "\x02\xff" + descriptor, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertImageAnimation(t, imageFixture{tc.name, tc.data, 1, 1}, tc.animated)
		})
	}
}

func TestLoadPNGAnimation(t *testing.T) {
	const signature = "\x89PNG\r\n\x1a\n"
	const imageHeader = "\x00\x00\x00\x17\x00\x00\x00\x11\x08\x02\x00\x00\x00"
	head := signature + pngChunkFixture("IHDR", imageHeader)
	imageData := pngChunkFixture("IDAT", "")
	end := pngChunkFixture("IEND", "")
	control := pngChunkFixture("acTL", "\x00\x00\x00\x02\x00\x00\x00\x00")
	for _, tc := range []struct {
		name, chunks string
		animated     bool
	}{
		{"static.png", imageData + end, false},
		{"static.apng", imageData + end, false},
		{"animated.apng", control + imageData + end, true},
		{"animated.png", control + imageData + end, true},
		{"single-frame.apng", pngChunkFixture("acTL", "\x00\x00\x00\x01\x00\x00\x00\x00") + imageData + end, false},
		{"late-actl.apng", imageData + control + end, false},
		{"after-iend.apng", end + control, false},
		{"truncated-actl.apng", control[:len(control)-1], false},
		{"wrong-actl-size.apng", pngChunkFixture("acTL", "\x00\x00\x00\x02") + imageData + end, false},
		{"overflowing-chunk.apng", "\xff\xff\xff\xfftEXt" + control + imageData + end, false},
		{"embedded-actl.apng", pngChunkFixture("tEXt", "note\x00"+control) + imageData + end, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertImageAnimation(t, imageFixture{tc.name, head + tc.chunks, 23, 17}, tc.animated)
		})
	}
}

func TestLoadWebPAnimation(t *testing.T) {
	const canvas = "\x02\x00\x00\x00\x2b\x01\x00\xaa\x01\x00"
	animated := webPFixture("VP8X", canvas)
	assertImageAnimation(t, imageFixture{"animated.webp", animated, 300, 427}, true)
	assertImageAnimation(t, imageFixture{"truncated.webp", animated[:len(animated)-1], 0, 0}, false)
}

func assertImageAnimation(t *testing.T, fixture imageFixture, want bool) {
	t.Helper()
	if doc := loadImageFixture(t, fixture); doc.Animated != want {
		t.Errorf("Load(%q).Animated = %t, want %t", fixture.name, doc.Animated, want)
	}
}

func pngChunkFixture(kind, payload string) string {
	data := binary.BigEndian.AppendUint32(nil, uint32(len(payload)))
	data = append(data, kind...)
	data = append(data, payload...)
	return string(binary.BigEndian.AppendUint32(data, crc32.ChecksumIEEE(data[4:])))
}
