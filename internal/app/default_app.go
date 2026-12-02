package app

import (
	"context"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/fileassoc"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// FileAssoc reads and changes whether the system opens code files with Huncrow.
type FileAssoc interface {
	Status(ctx context.Context) (fileassoc.Status, error)
	MakeDefault(ctx context.Context, names []string, progress fileassoc.Progress) (fileassoc.Outcome, error)
}

type defaultAppErrKind uint8

const (
	defaultAppErrNone defaultAppErrKind = iota
	defaultAppErrCheck
	defaultAppErrSet
)

// defaultAppState holds the cached default-editor status and in-flight task
// state for the Settings > Files section. It is mutated only on the UI thread.
type defaultAppState struct {
	gen                uint64
	loaded             bool
	loading            bool
	applying           bool
	hasStatus          bool
	status             fileassoc.Status
	err                error
	errKind            defaultAppErrKind
	systemSettingsHint bool
	refreshOnFocus     bool
}

func (d defaultAppState) statusText() string {
	if d.loading {
		return locales.SettingsDefaultAppChecking()
	}
	if d.err != nil {
		if d.errKind == defaultAppErrSet {
			return locales.SettingsDefaultAppSetFailed(d.err.Error())
		}
		return locales.SettingsDefaultAppCheckFailed(d.err.Error())
	}
	if !d.hasStatus {
		if d.systemSettingsHint {
			return ""
		}
		return locales.SettingsDefaultAppChecking()
	}
	switch d.status.State {
	case fileassoc.StateAll:
		return locales.SettingsDefaultAppAll(d.status.Total)
	case fileassoc.StatePartial:
		return locales.SettingsDefaultAppPartial(d.status.Default, d.status.Total)
	case fileassoc.StateNone:
		return locales.SettingsDefaultAppNone()
	default:
		return locales.SettingsDefaultAppUnavailable()
	}
}

func (d defaultAppState) buttonDisabled() bool {
	if d.loading || d.applying {
		return true
	}
	if d.err != nil || d.systemSettingsHint {
		return false
	}
	if !d.hasStatus {
		return true
	}
	return d.status.State == fileassoc.StateAll || d.status.State == fileassoc.StateUnavailable
}

func (w *Workbench) defaultAppSearchTexts(cat settingsCategory) []string {
	d := &w.defaultApp
	texts := []string{
		categoryName(cat),
		locales.SettingsDefaultAppTitle(),
		locales.SettingsDefaultAppButton(),
	}
	if status := d.statusText(); status != "" {
		texts = append(texts, status)
	}
	if d.systemSettingsHint {
		texts = append(texts, locales.SettingsDefaultAppSystemSettings())
	}
	return texts
}

func (w *Workbench) ensureDefaultAppLoaded() {
	if w.opts.FileAssoc == nil {
		return
	}
	d := &w.defaultApp
	if d.loaded || d.loading || d.applying {
		return
	}
	w.refreshDefaultApp()
}

func (w *Workbench) refreshDefaultApp() {
	fa := w.opts.FileAssoc
	if fa == nil {
		return
	}
	d := &w.defaultApp
	d.gen++
	gen := d.gen
	d.loading = true
	d.applying = false
	d.err = nil
	d.errKind = defaultAppErrNone
	d.systemSettingsHint = false
	d.refreshOnFocus = false
	ctx := w.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		st, err := fa.Status(ctx)
		w.updateLive(func() {
			if gen != w.defaultApp.gen {
				return
			}
			w.defaultApp.loading = false
			w.defaultApp.loaded = true
			if err != nil {
				w.defaultApp.err = err
				w.defaultApp.errKind = defaultAppErrCheck
				return
			}
			w.defaultApp.hasStatus = true
			w.defaultApp.status = st
			w.defaultApp.err = nil
			w.defaultApp.errKind = defaultAppErrNone
		})
	}()
}

func (w *Workbench) makeDefaultApp() {
	fa := w.opts.FileAssoc
	if fa == nil {
		return
	}
	d := &w.defaultApp
	if d.buttonDisabled() {
		return
	}
	d.gen++
	gen := d.gen
	d.applying = true
	d.err = nil
	d.errKind = defaultAppErrNone
	d.systemSettingsHint = false
	d.refreshOnFocus = false
	ctx := w.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		outcome, err := fa.MakeDefault(ctx, nil, nil)
		w.updateLive(func() {
			if gen != w.defaultApp.gen {
				return
			}
			w.defaultApp.applying = false
			if err != nil {
				w.defaultApp.err = err
				w.defaultApp.errKind = defaultAppErrSet
				return
			}
			switch outcome {
			case fileassoc.OutcomeApplied:
				w.refreshDefaultApp()
			case fileassoc.OutcomeSystemSettings:
				w.defaultApp.systemSettingsHint = true
				w.defaultApp.refreshOnFocus = true
			}
		})
	}()
}

func (w *Workbench) defaultAppFocused() {
	if w.opts.FileAssoc == nil || !w.defaultApp.refreshOnFocus || w.defaultApp.applying {
		return
	}
	w.refreshDefaultApp()
}

func (w *Workbench) defaultAppSettings(c *ui.Context, p *theme.Palette) {
	w.ensureDefaultAppLoaded()
	d := &w.defaultApp
	status := d.statusText()
	statusColor := p.Text2
	if d.err != nil {
		statusColor = p.Deleted
	}
	ui.Row(c).AlignItems(ui.Start).Gap(theme.Space16).Padding(theme.Space12, 0).
		BorderWidth(0, 0, theme.Hairline, 0).BorderColor(p.Line).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space4).Children(func() {
			ui.Text(c, locales.SettingsDefaultAppTitle()).FontSize(theme.FontBody).
				FontWeight(theme.WeightSemibold).TextColor(p.Text)
			if status != "" {
				ui.Text(c, status).FontSize(theme.FontSmall).TextColor(statusColor)
			}
			if d.systemSettingsHint {
				ui.Text(c, locales.SettingsDefaultAppSystemSettings()).FontSize(theme.FontSmall).TextColor(p.AccentText)
			}
		})
		setButtonDisabled(
			textButton(c.Key("set-default-app"), p, locales.SettingsDefaultAppButton(), buttonPrimary).Shrink(0),
			d.buttonDisabled(),
		).OnClick(w.makeDefaultApp)
	})
}
