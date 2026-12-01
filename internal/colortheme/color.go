package colortheme

import (
	"encoding/hex"
	"strings"
)

// Color is an sRGB value with 8-bit channels and straight alpha. Confine
// mutation of a shared Color to one goroutine.
type Color struct {
	R, G, B, A uint8
}

// ParseHex parses RGB, RGBA, RRGGBB, or RRGGBBAA with an optional leading '#'.
func ParseHex(s string) (Color, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	var digits [8]byte
	switch len(s) {
	case 3, 4:
		for i := range len(s) {
			digits[2*i], digits[2*i+1] = s[i], s[i]
		}
		s = string(digits[:2*len(s)])
	case 6, 8:
	default:
		return Color{}, false
	}

	channels := [4]byte{3: 255}
	if _, err := hex.Decode(channels[:], []byte(s)); err != nil {
		return Color{}, false
	}
	return Color{channels[0], channels[1], channels[2], channels[3]}, true
}

// Hex returns #rrggbb for an opaque color and #rrggbbaa otherwise.
func (c Color) Hex() string {
	channels := [4]byte{c.R, c.G, c.B, c.A}
	if c.A == 255 {
		return "#" + hex.EncodeToString(channels[:3])
	}
	return "#" + hex.EncodeToString(channels[:])
}

// WithAlpha returns a copy with alpha clamped to [0, 1] and rounded to a byte.
// NaN is treated as zero.
func (c Color) WithAlpha(a float32) Color {
	switch {
	case a >= 1:
		c.A = 255
	case a > 0:
		c.A = uint8(a*255 + 0.5)
	default:
		c.A = 0
	}
	return c
}
