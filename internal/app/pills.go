package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/theme"
)

// Pill is a segment of Pills: its text, and a count after it unless 0.
type Pill struct {
	Text  string
	Count int
}

// Pills creates text segments choosing *selected among items, as the bottom
// panel's Terminal | Problems | Output: a click chooses one, as do the arrow
// keys while it has the focus. label names the group for assistive
// technology. Give it a key with c.Key.
func Pills(c *ui.Context, label string, selected *int, items []Pill) ui.Element {
	p := theme.Of(c)
	parts := ui.SegmentedBase(c, selected, len(items))
	parts.Track.Label(label).Gap(theme.Space2).Padding(theme.Space2).
		Radius(theme.RadiusM).Background(p.Chrome).Border(theme.Hairline, p.Line)
	parts.Track.Children(func() {
		for i, it := range items {
			seg := parts.Segment(i).Height(theme.PillHeight).Padding(0, theme.Space10).Gap(theme.Space5).
				Radius(theme.RadiusS).Cursor(ui.CursorPointer)
			on := i == *selected
			color := p.Text2
			if on {
				theme.ShadowPill.On(seg.Background(p.Elev), p)
				color = p.Text
			} else if seg.Hovered() {
				color = p.Text
			}
			seg.Children(func() {
				t := ui.Text(c, it.Text).FontSize(theme.FontSmall).TextColor(color).SingleLine()
				if on {
					t.FontWeight(theme.WeightSemibold)
				}
				if it.Count > 0 {
					ui.Text(c, strconv.Itoa(it.Count)).FontSize(theme.FontCount).
						FontWeight(theme.WeightSemibold).TextColor(p.Deleted).SingleLine()
				}
			})
		}
	})
	return parts.Track
}
