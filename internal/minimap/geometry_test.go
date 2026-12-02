package minimap

import (
	"math"
	"testing"
)

var overflowing = Geometry{ContentHeight: 1000, ViewportHeight: 200, Height: 100, Scale: 0.25}

func TestLayout(t *testing.T) {
	for _, tt := range []struct {
		name string
		g    Geometry
		want Layout
	}{
		{"short content", Geometry{ContentHeight: 100, ViewportHeight: 200, Height: 80, Scale: 0.25}, Layout{0.25, 0, 0, 50}},
		{"overflow with no scroll range", Geometry{ContentHeight: 100, ViewportHeight: 200, Height: 20, Scale: 0.25}, Layout{0.25, 0, 0, 20}},
		{"top", overflowing, Layout{0.25, 0, 0, 50}},
		{"middle", Geometry{ContentHeight: 1000, ViewportHeight: 200, ScrollY: 400, Height: 100, Scale: 0.25}, Layout{0.25, 75, 25, 50}},
		{"bottom", Geometry{ContentHeight: 1000, ViewportHeight: 200, ScrollY: 800, Height: 100, Scale: 0.25}, Layout{0.25, 150, 50, 50}},
		{"fit ignores finite scale", Geometry{ContentHeight: 500, ViewportHeight: 100, ScrollY: 200, Height: 80, Scale: -40, Fit: true}, Layout{0.16, 0, 32, 16}},
		{"large minimum slider", Geometry{ContentHeight: 1000, ViewportHeight: 200, ScrollY: 800, Height: 100, Scale: 0.25, MinSlider: 60}, Layout{0.25, 150, 40, 60}},
		{"minimum slider fills minimap", Geometry{ContentHeight: 1000, ViewportHeight: 200, ScrollY: 800, Height: 100, Scale: 0.25, MinSlider: 110}, Layout{0.25, 150, 0, 100}},
		{"scroll past end", Geometry{ContentHeight: 1000, ViewportHeight: 200, ScrollY: 1000, MaxScroll: 1000, Height: 100, Scale: 0.25}, Layout{0.25, 150, 50, 50}},
		{"negative scroll", Geometry{ContentHeight: 1000, ViewportHeight: 200, ScrollY: -1, Height: 100, Scale: 0.25}, Layout{0.25, 0, 0, 50}},
		{"offset clamps at max scroll", Geometry{ContentHeight: 1000, ViewportHeight: 200, ScrollY: 1300, MaxScroll: 500, Height: 100, Scale: 0.25}, Layout{0.25, 150, 50, 50}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.g.Layout()
			checkNear(t, "Scale", got.Scale, tt.want.Scale)
			checkNear(t, "Offset", got.Offset, tt.want.Offset)
			checkNear(t, "SliderTop", got.SliderTop, tt.want.SliderTop)
			checkNear(t, "SliderHeight", got.SliderHeight, tt.want.SliderHeight)
		})
	}
}

func TestInvalidGeometry(t *testing.T) {
	for _, tt := range []struct {
		name string
		set  func(*Geometry)
	}{
		{"zero geometry", func(g *Geometry) { *g = Geometry{} }},
		{"zero content height", func(g *Geometry) { g.ContentHeight = 0 }},
		{"negative viewport height", func(g *Geometry) { g.ViewportHeight = -1 }},
		{"negative minimap height", func(g *Geometry) { g.Height = -1 }},
		{"zero scale", func(g *Geometry) { g.Scale = 0 }},
		{"NaN scroll", func(g *Geometry) { g.ScrollY = math.NaN() }},
		{"infinite max scroll", func(g *Geometry) { g.MaxScroll = math.Inf(1) }},
		{"infinite minimum slider", func(g *Geometry) { g.MinSlider = math.Inf(-1) }},
		{"NaN scale in fit", func(g *Geometry) { g.Fit, g.Scale = true, math.NaN() }},
		{"scaled content overflows", func(g *Geometry) { g.ContentHeight, g.Scale = math.MaxFloat64, 2 }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := overflowing
			tt.set(&g)
			if got := g.Layout(); got != (Layout{}) {
				t.Errorf("Layout = %+v, want zero", got)
			}
			checkNear(t, "ContentY", g.ContentY(10), 0)
			checkNear(t, "ScrollToCenter", g.ScrollToCenter(10), 0)
			checkNear(t, "DragScroll", g.DragScroll(300, 10), 0)
		})
	}
}

func TestScrollToCenter(t *testing.T) {
	fit := Geometry{ContentHeight: 400, ViewportHeight: 100, Height: 80, Fit: true}
	short := Geometry{ContentHeight: 400, ViewportHeight: 200, Height: 200, Scale: 0.25}
	minimum := overflowing
	minimum.MinSlider, minimum.ScrollY = 60, 750
	overscroll := overflowing
	overscroll.MaxScroll = 1000
	fixed := overflowing
	fixed.MaxScroll, fixed.ScrollY = 100, 80
	for _, tt := range []struct {
		name                      string
		g                         Geometry
		y, wantScroll, wantCenter float64
	}{
		{"scrolling minimap", overflowing, 50, 400, 50},
		{"top clamp", overflowing, -5, 0, 25},
		{"bottom clamp", overflowing, 150, 800, 75},
		{"fit", fit, 40, 150, 40},
		{"fixed content, partial slider travel", short, 60, 140, 60},
		{"bottom of partial slider travel", short, 190, 200, 75},
		{"minimum slider", minimum, 55, 400, 55},
		{"minimum slider limit", minimum, 75, 800, 70},
		{"already centered on the plateau", minimum, 70, 750, 70},
		{"scroll past end", overscroll, 45, 200, 45},
		{"scroll past end limit", overscroll, 90, 1000, 75},
		{"slider cannot move", fixed, 50, 80, 25},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := tt.g
			g.ScrollY = g.ScrollToCenter(tt.y)
			checkNear(t, "ScrollY", g.ScrollY, tt.wantScroll)
			layout := g.Layout()
			checkNear(t, "slider center", layout.SliderTop+layout.SliderHeight/2, tt.wantCenter)
		})
	}
}

func TestDragScroll(t *testing.T) {
	minimum := overflowing
	minimum.MinSlider = 60
	overscroll := overflowing
	overscroll.MaxScroll = 1000
	fixed := overflowing
	fixed.MinSlider = 100
	for _, tt := range []struct {
		name                           string
		g                              Geometry
		start, dy, wantScroll, wantTop float64
	}{
		{"down from middle", overflowing, 400, 15, 640, 40},
		{"up from middle", overflowing, 400, -15, 160, 10},
		{"top clamp", overflowing, 400, -50, 0, 0},
		{"bottom clamp", overflowing, 400, 50, 800, 50},
		{"move off minimum size plateau", minimum, 790, -15, 400, 25},
		{"move off overscroll plateau", overscroll, 900, -30, 200, 20},
		{"keep start on plateau without movement", overscroll, 900, 0, 900, 50},
		{"keep clamped start without movement", overscroll, 1100, 0, 1000, 50},
		{"move from clamped start", overflowing, -100, 5, 80, 5},
		{"slider fills track", fixed, 390, 10, 390, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := tt.g
			g.ScrollY = g.DragScroll(tt.start, tt.dy)
			checkNear(t, "ScrollY", g.ScrollY, tt.wantScroll)
			checkNear(t, "SliderTop", g.Layout().SliderTop, tt.wantTop)
		})
	}
}

func TestContentY(t *testing.T) {
	for _, tt := range []struct {
		name     string
		g        Geometry
		contentY float64
	}{
		{"overflowing content", Geometry{ContentHeight: 1000, ViewportHeight: 200, ScrollY: 400, Height: 100, Scale: 0.25}, 440},
		{"fitted content", Geometry{ContentHeight: 500, ViewportHeight: 100, Height: 80, Fit: true}, 175},
		{"blank area beneath short content", Geometry{ContentHeight: 100, ViewportHeight: 200, Height: 80, Scale: 0.25}, 280},
		{"blank area beneath overscrolled content", Geometry{ContentHeight: 100, ViewportHeight: 50, ScrollY: 100, MaxScroll: 100, Height: 80, Scale: 0.5}, 140},
		{"above content", overflowing, -20},
	} {
		t.Run(tt.name, func(t *testing.T) {
			layout := tt.g.Layout()
			y := tt.contentY*layout.Scale - layout.Offset
			checkNear(t, "ContentY", tt.g.ContentY(y), tt.contentY)
		})
	}
}

func TestLineAt(t *testing.T) {
	for _, tt := range []struct {
		name string
		tops []float64
		y    float64
		want int
	}{
		{"equal rows", []float64{0, 10, 20, 30}, 19, 1},
		{"on a row boundary", []float64{0, 10, 20, 30}, 20, 2},
		{"multiple folded rows", []float64{0, 10, 10, 10, 20}, 10, 3},
		{"folded first row", []float64{0, 0, 10, 20}, 0, 1},
		{"before folded rows", []float64{0, 10, 10, 10, 20}, 9, 0},
		{"negative y", []float64{0, 10, 20}, -1, 0},
		{"past end", []float64{0, 10, 20}, 50, 1},
		{"trailing folds", []float64{0, 10, 10, 10}, 10, 2},
		{"no rows", []float64{0}, 10, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := LineAt(len(tt.tops)-1, func(i int) float64 { return tt.tops[i] }, tt.y)
			if got != tt.want {
				t.Errorf("LineAt = %d, want %d", got, tt.want)
			}
		})
	}
}

func checkNear(t *testing.T, name string, got, want float64) {
	t.Helper()
	if !(math.Abs(got-want) <= 1e-9) {
		t.Errorf("%s = %g, want %g", name, got, want)
	}
}
