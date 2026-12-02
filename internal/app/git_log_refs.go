package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/theme"
)

// gitLogMaxRefBadges is how many ref badges a log row shows before the rest
// collapse into a "+N" badge.
const gitLogMaxRefBadges = 2

// gitLogRefNames drops the bare HEAD marker, which the row already shows in
// bold, and splits the names into the badges shown and the hidden count.
func gitLogRefNames(refs []gitx.CommitRef) (shown []string, hidden int, all []string) {
	for _, ref := range refs {
		if ref.Kind != gitx.RefHead || ref.Name != "HEAD" {
			all = append(all, ref.Name)
		}
	}
	shown = all[:min(len(all), gitLogMaxRefBadges)]
	return shown, len(all) - len(shown), all
}

// gitLogRefBadges lays the badges after the subject; they shrink (down to a
// readable minimum) before the subject does.
func gitLogRefBadges(c *ui.Context, p *theme.Palette, refs []gitx.CommitRef) {
	shown, hidden, all := gitLogRefNames(refs)
	badge := func(label, tip string) ui.Element {
		return ui.Text(c, label).FontSize(theme.FontCaption).TextColor(p.AccentText).
			SingleLine().MinWidth(theme.GitLogRefMinWidth).MaxWidth(theme.GitRefMaxWidth).Shrink(1).
			Padding(0, theme.Space4).Background(p.Select).Radius(theme.RadiusS).Tooltip(tip)
	}
	if len(shown) > 0 {
		// The named badges may clip away entirely; the count after them
		// stays so a crowded row still says it has more refs.
		ui.Row(c).Gap(theme.Space4).MinWidth(0).Shrink(1).Clip().Children(func() {
			for _, name := range shown {
				badge(name, name)
			}
		})
	}
	if hidden > 0 {
		badge("+"+strconv.Itoa(hidden), strings.Join(all, ", ")).Shrink(0)
	}
}
