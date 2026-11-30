package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// outputChannel selects which log stream the Output section shows.
type outputChannel int

const (
	outputApp outputChannel = iota
	outputGit
	outputChannelCount
)

// outputLogLimit caps stored entries per channel to bound memory usage.
const outputLogLimit = 1000

// outputLine is one timestamped entry in an output log channel.
type outputLine struct {
	at   time.Time
	text string
	err  bool
}

// outputState holds the Output section's channels and list state.
type outputState struct {
	channel outputChannel
	entries [outputChannelCount][]outputLine
	list    ui.ListState
	tail    bool
}

func (o *outputState) lines(ch outputChannel) []outputLine {
	if ch < 0 || ch >= outputChannelCount {
		return nil
	}
	return o.entries[ch]
}

func (o *outputState) append(ch outputChannel, at time.Time, isErr bool, text string) {
	if ch < 0 || ch >= outputChannelCount || text == "" {
		return
	}
	lines := append(o.entries[ch], outputLine{at: at, text: text, err: isErr})
	if len(lines) > outputLogLimit {
		lines = append([]outputLine(nil), lines[len(lines)-outputLogLimit:]...)
	}
	o.entries[ch] = lines
	if ch == o.channel {
		o.tail = true
	}
}

func (o *outputState) clear(ch outputChannel) {
	if ch < 0 || ch >= outputChannelCount {
		return
	}
	o.entries[ch] = nil
	if ch == o.channel {
		o.tail = false
		o.list.ScrollTo(0, ui.Start)
	}
}

func outputChannelName(ch outputChannel) string {
	if ch == outputGit {
		return locales.OutputChannelGit()
	}
	return locales.OutputChannelApp()
}

// logf records a log entry in ch's output channel.
func (w *Workbench) logf(ch outputChannel, isErr bool, msg string) {
	w.output.append(ch, time.Now(), isErr, msg)
}

// clearOutput clears the active output channel.
func (w *Workbench) clearOutput() {
	w.output.clear(w.output.channel)
}

// outputControls are the channel selector and clear button in the bottom
// panel's header while the Output section is active.
func (w *Workbench) outputControls(c *ui.Context, p *theme.Palette) {
	o := &w.output
	b := ui.ButtonBase(c.Key("output-channel")).Height(theme.PillHeight).MinWidth(theme.OutputChannelWidth).
		Padding(0, theme.Space8).Gap(theme.Space6).Radius(theme.RadiusS).
		Background(p.Elev).Border(theme.Hairline, p.Line).Label(locales.OutputChannel()).
		Tooltip(locales.OutputChannel())
	if b.Hovered() || b.Pressed() {
		b.Background(p.Hover.Over(p.Elev))
	}
	b.Children(func() {
		ui.Text(c, outputChannelName(o.channel)).FontSize(theme.FontSmall).TextColor(p.Text).Grow(1).SingleLine()
		ui.Icon(c, icons.ChevronDown).FontSize(theme.IconSmall).TextColor(p.Text3)
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		for ch := range outputChannelCount {
			if m.Item(outputChannelName(ch)).Radio(o.channel == ch).Chosen() {
				o.channel = ch
				o.tail = true
			}
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomStart, Self: ui.AnchorTopStart})

	IconButton{
		Icon: icons.Clear, Label: locales.ActionClearOutput(),
		Disabled: len(o.lines(o.channel)) == 0,
	}.Build(c.Key("output-clear")).OnClick(w.clearOutput)
}

// outputView renders the entries of the active output channel.
func (w *Workbench) outputView(c *ui.Context, p *theme.Palette) {
	o := &w.output
	lines := o.lines(o.channel)
	if len(lines) == 0 {
		emptyState(c, p, icons.Info, locales.OutputEmptyTitle(), locales.OutputEmpty())
		return
	}
	if o.tail {
		o.tail = false
		o.list.ScrollTo(len(lines)-1, ui.End)
	}
	o.list.Label = func(i int) string { return lines[i].text }
	ui.List(c.Key("output-list"), &o.list, len(lines)).Grow(1).MinHeight(0).
		Padding(theme.Space4, theme.Space12).Label(locales.PanelOutput()).Rows(func(row ui.ListRow) {
		l := lines[row.Index]
		rc := row.Context
		color := p.Text
		if l.err {
			color = p.Deleted
		}
		ui.Row(rc).Height(theme.OutputRowHeight).Gap(theme.Space8).
			Font(theme.CodeFont).FontSize(theme.FontSmall).Children(func() {
			ui.Text(rc, l.at.Format("15:04:05")).Width(theme.OutputTimeWidth).Shrink(0).
				TextColor(p.Text3).SingleLine()
			ui.Text(rc, l.text).Grow(1).MinWidth(0).TextColor(color).SingleLine()
		})
	})
}

// problemsState holds diagnostic summary counts for M5 integration.
type problemsState struct {
	errors   int
	warnings int
}

// problemCount returns the total number of diagnostics for the Problems pill.
func (w *Workbench) problemCount() int {
	return w.problems.errors + w.problems.warnings
}

// problemsView renders the Problems section (empty until LSP diagnostics land in M5).
func (w *Workbench) problemsView(c *ui.Context, p *theme.Palette) {
	emptyState(c, p, icons.Check, locales.ProblemsEmptyTitle(), locales.ProblemsEmpty())
}
