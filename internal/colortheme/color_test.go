package colortheme

import (
	"math"
	"testing"
)

func TestColorHex(t *testing.T) {
	cases := []struct {
		input string
		color Color
		hex   string
	}{
		{"#AbC", Color{0xaa, 0xbb, 0xcc, 255}, "#aabbcc"},
		{"12aB", Color{0x11, 0x22, 0xaa, 0xbb}, "#1122aabb"},
		{"0012FE", Color{0, 0x12, 0xfe, 255}, "#0012fe"},
		{"#010203FF", Color{1, 2, 3, 255}, "#010203"},
		{"#00000000", Color{}, "#00000000"},
		{"  #01234567 \t", Color{1, 0x23, 0x45, 0x67}, "#01234567"},
	}
	for _, tc := range cases {
		c, ok := ParseHex(tc.input)
		if !ok || c != tc.color || c.Hex() != tc.hex {
			t.Errorf("ParseHex(%q) = %+v, %v, formats as %s; want %+v, true, %s", tc.input, c, ok, c.Hex(), tc.color, tc.hex)
		}
	}
	for _, invalid := range []string{"", "#", "12", "12345", "1234567", "123456789", "##123", "xx0123", "+01234", "01_234", "0x0123", "1 2345"} {
		if c, ok := ParseHex(invalid); ok || c != (Color{}) {
			t.Errorf("ParseHex(%q) = %+v, %v; want zero color and false", invalid, c, ok)
		}
	}
}

func TestColorWithAlpha(t *testing.T) {
	c := Color{10, 20, 30, 40}
	for _, tc := range []struct {
		alpha float32
		want  uint8
	}{
		{-1, 0}, {0, 0}, {0.1, 26}, {0.5, 128}, {0.7, 179}, {1, 255}, {2, 255},
		{float32(math.Inf(-1)), 0}, {float32(math.Inf(1)), 255}, {float32(math.NaN()), 0},
	} {
		if got := c.WithAlpha(tc.alpha); got != (Color{10, 20, 30, tc.want}) {
			t.Errorf("WithAlpha(%v) = %+v; want %d alpha and unchanged RGB", tc.alpha, got, tc.want)
		}
	}
}
