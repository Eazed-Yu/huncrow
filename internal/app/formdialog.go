package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// formDialog owns a modal form's input, validation, and submission lifecycle.
// Its body builds controls against persistent state owned by the caller.
type formDialog struct {
	id, title, primary string
	wide, danger       bool
	repoBound          bool
	repo               *repoState
	focusPrimary       bool
	modSubmit          bool
	noEnterSubmit      bool
	open, running      bool
	disabled           bool
	err, progress      string
	rules              []formRule
	edited             map[*string]bool
	attempted          bool
	body               func(*ui.Context, *theme.Palette, *formDialog)
	submit, cancel     func()
	cancelRunning      func()
	available          func() bool
	cancelLabel        string
	submitKey          string
	generation         uint64
}

type formRule struct {
	value *string
	check func() string
}

func (w *Workbench) showForm(d *formDialog) {
	if w.form != nil && w.form != d && w.form.running {
		return
	}
	d.open = true
	w.form = d
}

func (d *formDialog) canSubmit() bool {
	return d.submit != nil && !d.running && !d.disabled && (d.available == nil || d.available()) && d.validation(false) == ""
}

func (d *formDialog) trySubmit() {
	if d.running || d.submit == nil {
		return
	}
	d.attempted = true
	if d.canSubmit() {
		d.submit()
	}
}

func (d *formDialog) validation(visibleOnly bool) string {
	for _, rule := range d.rules {
		if !visibleOnly || d.attempted || d.edited[rule.value] {
			if message := rule.check(); message != "" {
				return message
			}
		}
	}
	return ""
}

func (d *formDialog) edit(value *string) {
	if d.edited == nil {
		d.edited = make(map[*string]bool)
	}
	d.edited[value] = true
}

func (w *Workbench) dismissForm(d *formDialog) {
	if w.form != d {
		return
	}
	if d.running {
		d.open = true
		if d.cancelRunning != nil {
			d.cancelRunning()
		}
		return
	}
	w.form = nil
	if d.cancel != nil {
		d.cancel()
	}
}

func (w *Workbench) formView(c *ui.Context, p *theme.Palette) {
	d := w.form
	if d == nil {
		return
	}
	width := theme.DialogWidth
	if d.wide {
		width = theme.GitWideDialogWidth
	}
	ui.DialogBase(c.Key(d.id), &d.open, func(backdrop, panel ui.Element) {
		backdrop.Background(p.Shadow.Alpha(theme.ScrimAlpha))
		theme.ShadowDialog.On(panel, p).Width(width).MaxWidthPercent(theme.SetupDialogMaxWidthPercent).
			MaxHeightPercent(theme.DialogMaxHeightPercent).Column().Padding(theme.Space20).Gap(theme.Space10).AlignItems(ui.Stretch).
			Radius(theme.RadiusXL).Background(p.Elev).Border(theme.Hairline, p.Line).Label(d.title)
		if d.modSubmit {
			if key := w.shortcut("git.submitPush"); key.Single {
				panel.OnShortcut(key.Mods, key.Key, func() { w.run("git.submitPush") })
			}
		}
		panel.Children(func() {
			ui.Text(c, d.title).FontSize(theme.FontTitle).FontWeight(theme.WeightSemibold).TextColor(p.Text)
			d.body(c, p, d)
			message := d.err
			if message == "" {
				message = d.validation(true)
			}
			if message != "" {
				ui.Text(c, message).FontSize(theme.FontUI).TextColor(p.Deleted)
			}
			if d.progress != "" {
				ui.Text(c, d.progress).FontSize(theme.FontSmall).TextColor(p.Text2).SingleLine()
			}
			w.formButtons(c, p, d)
		})
		if d.submit != nil && !d.modSubmit && !d.noEnterSubmit && !d.danger && panel.OverlayShortcut(0, ui.KeyEnter) {
			d.trySubmit()
		}
	})
	if !d.open {
		w.dismissForm(d)
	}
}

func (w *Workbench) formButtons(c *ui.Context, p *theme.Palette, d *formDialog) {
	ui.Row(c).Gap(theme.Space8).Margin(theme.Space6, 0, 0, 0).Children(func() {
		ui.Spacer(c)
		label := d.cancelLabel
		if label == "" {
			label = locales.ActionCancel()
		}
		cancel := textButton(c.Key("form-cancel"), p, label, buttonNormal)
		setButtonDisabled(cancel, d.running && d.cancelRunning == nil).OnClick(func() { w.dismissForm(d) })
		if d.danger {
			cancel.AutoFocus()
		}
		if d.submit == nil {
			return
		}
		kind, primary := buttonPrimary, d.primary
		if d.danger {
			kind = buttonDanger
		}
		if d.running {
			primary = locales.GitFormWorking()
		}
		key := d.submitKey
		if key == "" {
			key = "form-submit"
		}
		button := setButtonDisabled(textButton(c.Key(key), p, primary, kind), !d.canSubmit())
		button.OnClick(d.trySubmit)
		if d.focusPrimary && !d.danger {
			button.AutoFocus()
		}
	})
}

func (d *formDialog) input(c *ui.Context, p *theme.Palette, label string, value *string, focus bool) ui.Element {
	in := ui.TextInputBase(c, value).Height(theme.ButtonHeight).MinWidth(0).Grow(1).
		Padding(0, theme.Space8).Radius(theme.RadiusM).Background(p.Base).Border(theme.Hairline, p.Line).
		FontSize(theme.FontUI).TextColor(p.Text).CaretColor(p.Accent).PlaceholderColor(p.Text3).
		Label(label).Disabled(d.running)
	if focus && !d.danger {
		in.AutoFocus()
	}
	if in.Changed() {
		d.edit(value)
	}
	return in
}

func (d *formDialog) field(c *ui.Context, p *theme.Palette, key, label string, value *string, focus bool, example ...string) {
	ui.Column(c.Key(key)).AlignItems(ui.Stretch).Gap(theme.Space4).Children(func() {
		ui.Text(c, label).FontSize(theme.FontSmall).TextColor(p.Text2)
		d.input(c.Key("input"), p, label, value, focus).Placeholder(firstOr(example, "")).OnSubmit(d.trySubmit)
	})
}

func (d *formDialog) check(c *ui.Context, p *theme.Palette, label string, value *bool, disabled bool) ui.Element {
	box := ui.CheckboxBase(c, value).Row().Gap(theme.Space8).Height(theme.ButtonHeight).Label(label)
	setButtonDisabled(box, disabled || d.running)
	if !d.modSubmit && !d.noEnterSubmit && !d.danger && d.submit != nil {
		box.OnShortcut(0, ui.KeyEnter, d.trySubmit)
	}
	box.Children(func() {
		color := p.Text
		if disabled || d.running {
			color = p.Text3
		}
		mark := ui.Box(c).Size(theme.CheckSize, theme.CheckSize).Center().Radius(theme.RadiusS).
			Background(p.Base).Border(theme.Hairline, p.Line)
		if box.Hovered() && !disabled && !d.running {
			mark.Background(p.Hover)
		}
		if *value {
			mark.Background(p.Select).BorderColor(p.Accent)
			mark.Children(func() {
				ui.Icon(c, icons.Check).FontSize(theme.IconSmall).TextColor(p.AccentText)
			})
		}
		ui.Text(c, label).FontSize(theme.FontUI).TextColor(color)
	})
	return box
}

func formRequired(value string) string {
	if strings.TrimSpace(value) == "" {
		return locales.GitFieldRequired()
	}
	return ""
}

func requiredField(value *string) formRule {
	return formRule{value, func() string { return formRequired(*value) }}
}

// gitFormRead returns results only while their originating form and repository
// are current. A newer read invalidates the old form generation.
func gitFormRead[T any](w *Workbench, d *formDialog, read func(*gitx.Repo, context.Context) (T, error), apply func(T, error)) {
	d.generation++
	rs := d.repo
	if rs == nil {
		rs = w.git.repoState
	}
	seq, gen := d.generation, rs.gen
	ctx, repo := rs.ctx, rs.repo
	go func() {
		result, err := read(repo, ctx)
		w.update(func() {
			if w.gitFormCurrentFor(d, rs, seq, gen) {
				apply(result, err)
			}
		})
	}()
}

func (w *Workbench) gitFormCurrent(d *formDialog, seq, gen uint64) bool {
	return w.gitFormCurrentFor(d, w.git.repoState, seq, gen)
}

func (w *Workbench) gitFormCurrentFor(d *formDialog, rs *repoState, seq, gen uint64) bool {
	if d.repo != nil {
		return w.form == d && d.open && d.generation == seq && w.git.repoValid(rs, gen)
	}
	return w.form == d && d.open && d.generation == seq && w.git.repoIsCurrent(rs, gen)
}

func (w *Workbench) showGitForm(d *formDialog) {
	rs := w.git.repoState
	d.repoBound = true
	d.repo = rs
	d.available = func() bool { return w.git.isActiveRepoState(rs) && rs.repo != nil && !rs.writeBlocked() }
	w.showForm(d)
}

func (w *Workbench) showGitFormFor(rs *repoState, d *formDialog) {
	if rs == nil || rs == w.git.repoState {
		w.showGitForm(d)
		return
	}
	gen := rs.gen
	d.repoBound = true
	d.repo = rs
	d.available = func() bool { return w.git.repoValid(rs, gen) && rs.repo != nil && !rs.writeBlocked() }
	w.showForm(d)
}

func (w *Workbench) submitGitForm(d *formDialog, command string, integration bool, op gitMutation, done func()) {
	d.err = ""
	rs := d.repo
	if rs == nil {
		rs = w.git.repoState
	}
	gen := rs.gen
	d.running = w.startGitMutationFor(rs, command, integration, op, func(err error) {
		d.running = false
		if !w.git.repoValid(rs, gen) {
			return
		}
		if err != nil {
			d.err = gitMessage(err)
			w.gitFailed(err, command)
			return
		}
		if w.form == d {
			w.form = nil
		}
		done()
	})
}
