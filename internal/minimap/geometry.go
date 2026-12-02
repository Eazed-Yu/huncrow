package minimap

import (
	"math"
	"sort"
)

// Geometry describes the editor (or diff) and minimap as last laid out.
type Geometry struct {
	// ContentHeight is LineTop of the line count. ViewportHeight is the editor
	// height in view, and ScrollY is its current scroll position.
	ContentHeight, ViewportHeight, ScrollY float64
	// MaxScroll is the largest allowed ScrollY. When <= 0, it defaults to
	// max(ContentHeight-ViewportHeight, 0).
	MaxScroll float64
	// Height is the minimap's on-screen height.
	Height float64
	// Scale is minimap DIPs per editor DIP. Fit uses Height/ContentHeight.
	Scale float64
	Fit   bool
	// MinSlider is the lower bound on the slider height.
	MinSlider float64
}

// Layout positions content and the viewport slider in minimap coordinates.
type Layout struct {
	// Scale is the effective scale. A content y maps to y*Scale - Offset.
	Scale, Offset float64
	// SliderTop and SliderHeight place the slider.
	SliderTop, SliderHeight float64
}

// Layout scales the content and scrolls any overflow proportionally to the
// editor's ScrollY. It clamps the slider within the minimap's height. Zero or
// negative content, viewport, or minimap heights and non-finite inputs yield
// a zero Layout. A nonpositive Scale is invalid unless Fit is set.
func (g Geometry) Layout() Layout {
	return g.measure().layout(g.ScrollY)
}

// ContentY returns the editor content coordinate shown at minimap y. The
// coordinate can be outside the content when y is in blank space.
func (g Geometry) ContentY(y float64) float64 {
	layout := g.Layout()
	if layout.Scale == 0 || !finite(y) {
		return 0
	}
	return (y + layout.Offset) / layout.Scale
}

// ScrollToCenter returns the editor scroll position that centers the slider
// at minimap y, clamped to the editor's scroll range.
func (g Geometry) ScrollToCenter(y float64) float64 {
	m := g.measure()
	if m.scale == 0 || !finite(y) {
		return 0
	}
	return m.scrollAt(y-m.sliderHeight/2, clamp(g.ScrollY, m.maxScroll))
}

// DragScroll returns the clamped editor scroll position that moves the slider
// top by dy minimap DIPs from its position at startScroll.
func (g Geometry) DragScroll(startScroll, dy float64) float64 {
	m := g.measure()
	if m.scale == 0 || !finite(startScroll) || !finite(dy) {
		return 0
	}
	start := clamp(startScroll, m.maxScroll)
	return m.scrollAt(m.layout(start).SliderTop+dy, start)
}

type measurements struct {
	scale, overflow, maxScroll           float64
	sliderHeight, sliderLimit, slideRate float64
}

func (g Geometry) measure() measurements {
	for _, value := range [...]float64{g.ContentHeight, g.ViewportHeight, g.ScrollY, g.MaxScroll, g.Height, g.Scale, g.MinSlider} {
		if !finite(value) {
			return measurements{}
		}
	}
	if g.ContentHeight <= 0 || g.ViewportHeight <= 0 || g.Height <= 0 {
		return measurements{}
	}
	scale, content := g.Scale, g.ContentHeight*g.Scale
	if g.Fit {
		scale, content = g.Height/g.ContentHeight, g.Height
	}
	if scale <= 0 || !finite(scale) || !finite(content) {
		return measurements{}
	}
	maxScroll := g.MaxScroll
	if maxScroll <= 0 {
		maxScroll = max(g.ContentHeight-g.ViewportHeight, 0)
	}
	overflow := max(content-g.Height, 0)
	height := min(g.Height, max(g.ViewportHeight*scale, g.MinSlider))
	var rate float64
	if maxScroll > 0 {
		// The editor moves by scale per unit of scroll and the minimap
		// content moves in the same direction by overflow/maxScroll.
		rate = max(scale-overflow/maxScroll, 0)
	}
	return measurements{
		scale:        scale,
		overflow:     overflow,
		maxScroll:    maxScroll,
		sliderHeight: height,
		sliderLimit:  g.Height - height,
		slideRate:    rate,
	}
}

func (m measurements) layout(scroll float64) Layout {
	if m.scale == 0 {
		return Layout{}
	}
	var offset float64
	if m.maxScroll > 0 {
		offset = m.overflow * (clamp(scroll, m.maxScroll) / m.maxScroll)
	}
	return Layout{
		Scale:        m.scale,
		Offset:       offset,
		SliderTop:    clamp(scroll*m.scale-offset, m.sliderLimit),
		SliderHeight: m.sliderHeight,
	}
}

func (m measurements) scrollAt(top, reference float64) float64 {
	limit := m.layout(m.maxScroll).SliderTop
	if m.slideRate == 0 || limit == 0 || top == m.layout(reference).SliderTop {
		// A stationary slider, including a drag at zero distance, cannot
		// identify a unique scroll position. Keep the reference position.
		return reference
	}
	if top >= limit {
		return m.maxScroll
	}
	return clamp(top/m.slideRate, m.maxScroll)
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func clamp(value, limit float64) float64 {
	return min(max(value, 0), limit)
}

// LineAt returns the last line whose top is at or above y, clamped to [0, n-1].
// Equal tops select the last line at that top, skipping folded lines. top(i)
// must be nondecreasing for i in [0, n]. LineAt returns 0 for n <= 0.
func LineAt(n int, top func(int) float64, y float64) int {
	if n <= 0 {
		return 0
	}
	return max(0, sort.Search(n, func(i int) bool { return top(i) > y })-1)
}
