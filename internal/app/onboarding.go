package app

import (
	"context"
	"slices"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/keymap"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type onboardingStep int

const (
	onboardingLanguage onboardingStep = iota
	onboardingAppearance
	onboardingKeymap
	onboardingImport
	onboardingStepCount
)

type onboardingState struct {
	open, pending, focus, marked bool
	step                         onboardingStep
	checkCancel                  context.CancelFunc
	writes                       sync.WaitGroup
}

func (w *Workbench) hasSetupDialog() bool { return w.onboarding.open || w.vscode.open }

func (w *Workbench) checkOnboarding() {
	dir := w.stateDir()
	if w.opts.SkipOnboarding || dir == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.onboarding.checkCancel = cancel
	go func() {
		done := session.OnboardingDone(dir)
		w.update(func() {
			if ctx.Err() != nil || w.shutDown {
				return
			}
			cancel()
			w.onboarding.checkCancel = nil
			w.onboarding.pending = !done
		})
	}()
}

func (w *Workbench) maybeOpenOnboarding() {
	if w.onboarding.pending && !w.hasModalOrOverlay() && w.standaloneLoad == nil {
		w.openOnboarding()
	}
}

func (w *Workbench) openOnboarding() {
	if w.shutDown || w.hasModalDialog() {
		return
	}
	w.cancelOnboardingCheck()
	w.closePopupMenu()
	w.onboarding.open, w.onboarding.focus, w.onboarding.marked = true, true, false
	w.onboarding.step = onboardingLanguage
}

func (w *Workbench) cancelOnboardingCheck() {
	if cancel := w.onboarding.checkCancel; cancel != nil {
		cancel()
		w.onboarding.checkCancel = nil
	}
	w.onboarding.pending = false
}

func (w *Workbench) moveOnboarding(to onboardingStep) {
	o := &w.onboarding
	if !o.open || w.vscode.running || to < onboardingLanguage || to >= onboardingStepCount || to == o.step {
		return
	}
	o.step, o.focus = to, true
	if to == onboardingImport && !w.vscode.started {
		w.detectVSCodeInstalls()
	}
}

func (w *Workbench) advanceOnboarding() {
	if w.onboarding.step != onboardingImport {
		w.moveOnboarding(w.onboarding.step + 1)
	} else if w.vscode.canImport() {
		w.beginVSCodeImport()
	} else if !w.vscode.running {
		w.finishOnboarding()
	}
}

// finishOnboarding is shared by Skip, Escape, and Finish.
func (w *Workbench) finishOnboarding() {
	if !w.onboarding.open || w.vscode.closing {
		return
	}
	w.onboarding.open = w.cancelVSCodeDialog()
	w.recordOnboardingDone()
}

func (w *Workbench) recordOnboardingDone() {
	if w.onboarding.marked {
		return
	}
	w.onboarding.marked = true
	dir := w.stateDir()
	w.onboarding.writes.Go(func() {
		if err := session.MarkOnboardingDone(dir); err != nil {
			w.update(func() { w.toast(locales.OnboardingSaveFailed(err.Error())) })
		}
	})
}

func (w *Workbench) stopSetup() {
	w.cancelOnboardingCheck()
	w.vscode.cancelJobs()
	w.onboarding.writes.Wait()
}

func (w *Workbench) onboardingView(c *ui.Context, p *theme.Palette) {
	o := &w.onboarding
	if !o.open {
		return
	}
	open := true
	ui.DialogBase(c.Key("onboarding"), &open, func(backdrop, panel ui.Element) {
		styleSetupDialog(backdrop, panel, p, locales.ActionOnboardingShow())
		panel.Children(func() {
			w.onboardingHeading(c, p)
			focusFooter := false
			setupDialogScroll(c.Key(o.step)).Height(theme.OnboardingBodyHeight).Children(func() {
				focusFooter = !w.onboardingContent(c, p)
			})
			w.onboardingFooter(c, p, focusFooter && (o.focus || w.vscode.focus))
		})
	})
	o.focus = false
	if !open {
		w.finishOnboarding()
	}
}

func styleSetupDialog(backdrop, panel ui.Element, p *theme.Palette, label string) {
	backdrop.Background(p.Shadow.Alpha(theme.ScrimAlpha))
	theme.ShadowDialog.On(panel, p).Width(theme.SetupDialogWidth).MaxWidthPercent(theme.SetupDialogMaxWidthPercent).
		Padding(theme.Space24).Gap(theme.Space16).Radius(theme.RadiusXL).
		Background(p.Elev).Border(theme.Hairline, p.Line).AlignItems(ui.Stretch).Label(label)
}

func setupDialogScroll(c *ui.Context) ui.Element {
	// Put the overlay scrollbar in the panel's padding, alongside the content.
	return ui.Scroll(c).MinHeight(0).AlignItems(ui.Stretch).
		MarginX(-theme.ScrollbarGutter).PaddingX(theme.ScrollbarGutter)
}

func (w *Workbench) onboardingHeading(c *ui.Context, p *theme.Palette) {
	step := w.onboarding.step
	ui.Row(c).Gap(theme.Space12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, locales.OnboardingProgress(int(step)+1, int(onboardingStepCount))).
			FontSize(theme.FontSmall).TextColor(p.Text2)
		for i := range onboardingStepCount {
			color := p.Line
			if i == step {
				color = p.Accent
			}
			ui.Box(c).Size(theme.SetupProgressDot, theme.SetupProgressDot).Radius(theme.RadiusFull).Background(color)
		}
	})
	var name, hint string
	switch step {
	case onboardingLanguage:
		name, hint = locales.OnboardingLanguageTitle(), locales.OnboardingLanguageHint()
	case onboardingAppearance:
		name, hint = locales.OnboardingAppearanceTitle(), locales.OnboardingAppearanceHint()
	case onboardingKeymap:
		name, hint = locales.OnboardingKeymapTitle(), locales.OnboardingKeymapHint()
	case onboardingImport:
		name, hint = locales.VsCodeImportTitle(), locales.OnboardingImportHint()
	}
	setupHeading(c, p, name, hint)
}

func setupHeading(c *ui.Context, p *theme.Palette, title, hint string) {
	ui.Column(c).AlignItems(ui.Stretch).Gap(theme.Space4).Children(func() {
		ui.Text(c, title).FontSize(theme.FontTitle).FontWeight(theme.WeightSemibold).TextColor(p.Text)
		ui.Text(c, hint).FontSize(theme.FontUI).TextColor(p.Text2)
	})
}

func (w *Workbench) onboardingContent(c *ui.Context, p *theme.Palette) bool {
	switch w.onboarding.step {
	case onboardingLanguage:
		w.onboardingLanguages(c, p)
	case onboardingAppearance:
		w.onboardingThemes(c, p)
	case onboardingKeymap:
		w.onboardingKeymaps(c, p)
	case onboardingImport:
		return w.vsCodeImportPanel(c, p, w.onboarding.focus)
	}
	return true
}

func (w *Workbench) onboardingFooter(c *ui.Context, p *theme.Palette, focus bool) {
	o, v := &w.onboarding, &w.vscode
	hasResult := o.step == onboardingImport && v.result != nil
	ui.Row(c).Gap(theme.Space8).Children(func() {
		if !hasResult {
			skip := setupSkipButton(c.Key("skip"), p).OnClick(w.finishOnboarding)
			setButtonDisabled(skip, v.closing)
			if focus && !v.closing {
				skip.Focus()
			}
		}
		ui.Spacer(c)
		if o.step != onboardingLanguage && !hasResult {
			b := textButton(c.Key("back"), p, locales.OnboardingBack(), buttonNormal)
			setButtonDisabled(b, v.running).OnClick(func() { w.moveOnboarding(o.step - 1) })
		}
		label, disabled := locales.OnboardingNext(), false
		if o.step == onboardingImport {
			label, disabled = locales.OnboardingFinish(), v.running
			if v.canImport() {
				label, disabled = locales.OnboardingImportFinish(), w.settingsSaving
			}
		}
		primary := setButtonDisabled(textButton(c.Key("next"), p, label, buttonPrimary), disabled)
		primary.OnClick(w.advanceOnboarding)
		if hasResult && focus {
			primary.Focus()
		}
		v.focus = false
	})
}

func setupSkipButton(c *ui.Context, p *theme.Palette) ui.Element {
	label := locales.OnboardingSkip()
	b := ui.ButtonBase(c).Height(theme.ButtonHeight).Padding(0, theme.Space8).Radius(theme.RadiusM).
		Label(label).Cursor(ui.CursorPointer)
	if b.Hovered() || b.Pressed() {
		b.Background(p.Hover)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(theme.FontUI).TextColor(p.Text2).SingleLine()
	})
	return b
}

func (w *Workbench) onboardingLanguages(c *ui.Context, p *theme.Palette) {
	ui.Column(c).AlignItems(ui.Stretch).Gap(theme.Space4).Children(func() {
		for i, choice := range w.localeChoices() {
			m := onboardingChoice(c.Key(choice.tag), p, choice.label(), choice.selected, choice.unavailable)
			m.AlignItems(ui.Center).Children(func() { onboardingChoiceLabel(c, p, choice.label(), choice.selected) })
			m.OnClick(func() { w.setLocaleSetting(choice.tag) })
			if i == 0 && w.onboarding.focus {
				m.Focus()
			}
		}
	})
}

func (w *Workbench) onboardingThemes(c *ui.Context, p *theme.Palette) {
	ui.Row(c).AlignItems(ui.Stretch).Gap(theme.Space8).Children(func() {
		for _, mode := range []theme.Mode{theme.ModeSystem, theme.ModeLight, theme.ModeDark} {
			selected, label := mode == w.mode, modeName(mode)
			b := onboardingChoice(c.Key(mode), p, label, selected, false).Grow(1).MinWidth(0)
			b.Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Gap(theme.Space8).Children(func() {
					onboardingChoiceLabel(c, p, label, selected)
					onboardingThemePreview(c, mode)
				})
			})
			b.OnClick(func() { w.setMode(mode) })
			if mode == theme.ModeSystem && w.onboarding.focus {
				b.Focus()
			}
		}
	})
}

func onboardingThemePreview(c *ui.Context, mode theme.Mode) {
	ui.Row(c).Height(theme.ThemePreviewHeight).AlignItems(ui.Stretch).Radius(theme.RadiusS).Clip().Children(func() {
		if mode == theme.ModeSystem {
			for _, pal := range []theme.Palette{theme.Light, theme.Dark} {
				ui.Column(c).Grow(1).MinWidth(0).Clip().Children(func() {
					themePreviewMini(c, pal, false)
				})
			}
			return
		}
		themePreviewMini(c, *theme.For(mode == theme.ModeDark), false)
	})
}

func (w *Workbench) onboardingKeymaps(c *ui.Context, p *theme.Palette) {
	ui.Row(c).AlignItems(ui.Stretch).Gap(theme.Space8).Children(func() {
		for i, preset := range keymap.Presets() {
			selected := string(preset) == w.set.WorkbenchKeymap
			label := enumLabel("workbench.keymap", string(preset))
			b := onboardingChoice(c.Key(preset), p, label, selected, false).Grow(1).MinWidth(0)
			b.Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Gap(theme.Space8).Children(func() {
					onboardingChoiceLabel(c, p, label, selected)
					w.onboardingKeymapSample(c, p, preset)
				})
			})
			b.OnClick(func() {
				w.set.WorkbenchKeymap = string(preset)
				w.commitSettings()
			})
			if i == 0 && w.onboarding.focus {
				b.Focus()
			}
		}
	})
}

func (w *Workbench) onboardingKeymapSample(c *ui.Context, p *theme.Palette, preset keymap.Preset) {
	defaults := keymap.PresetDefaults(preset, w.goos)
	for _, action := range []string{"omnibar.commands", "omnibar.files", "editor.toggleComment", "editor.definition"} {
		ui.Row(c.Key(action)).Gap(theme.Space4).Children(func() {
			ui.Text(c, actionName(action)).FontSize(theme.FontSmall).TextColor(p.Text2).Grow(1).MinWidth(0)
			if i := slices.IndexFunc(defaults, func(b keymap.Binding) bool { return b.Action == action }); i >= 0 {
				if chord, err := keymap.Parse(defaults[i].Keys, w.goos); err == nil {
					kbd(c, p, keymap.Format(chord, w.goos))
				}
			}
		})
	}
}

func onboardingChoice(c *ui.Context, p *theme.Palette, label string, selected, disabled bool) ui.Element {
	line := p.Line
	if selected {
		line = p.Accent
	}
	b := ui.ButtonBase(c).Padding(theme.Space8, theme.Space10).Radius(theme.RadiusM).
		Border(theme.Hairline, line).Label(label).AccessSelected(selected)
	if !selected && !disabled && b.Hovered() {
		b.Background(p.Hover)
	}
	return setButtonDisabled(b, disabled)
}

func onboardingChoiceLabel(c *ui.Context, p *theme.Palette, label string, selected bool) {
	ui.Row(c).AlignItems(ui.Center).Grow(1).Gap(theme.Space6).Children(func() {
		ui.Text(c, label).FontSize(theme.FontUI).TextColor(p.Text).Grow(1).MinWidth(0)
		if selected {
			ui.Icon(c, icons.Check).FontSize(theme.IconSmall).TextColor(p.AccentText)
		}
	})
}

type guideSetting struct {
	name, hint, action string
	open               func()
}

func (w *Workbench) guideSettings(matches func(...string) bool) []guideSetting {
	var visible []guideSetting
	for _, row := range []guideSetting{
		{actionName(actionOnboarding), locales.GuideWalkthroughHint(), locales.GuideWalkthroughButton(), w.openOnboarding},
		{locales.VsCodeImportTitle(), locales.GuideImportHint(), actionName(actionImportVSCode), w.openVSCodeImport},
	} {
		if matches(row.name, row.hint, row.action, locales.GuideImportSection()) {
			visible = append(visible, row)
		}
	}
	return visible
}

func guideSettingsSection(c *ui.Context, p *theme.Palette, rows []guideSetting) {
	ui.Column(c).AlignItems(ui.Stretch).Children(func() {
		ui.Text(c, locales.GuideImportSection()).FontSize(theme.FontBody).FontWeight(theme.WeightSemibold).
			TextColor(p.Text).Padding(theme.Space8, 0, 0, 0)
		for _, row := range rows {
			ui.Row(c.Key(row.action)).Padding(theme.Space12, 0).Gap(theme.Space12).Wrap().AlignItems(ui.Center).
				BorderWidth(0, 0, theme.Hairline, 0).BorderColor(p.Line).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space3).Children(func() {
					ui.Text(c, row.name).FontSize(theme.FontUI).FontWeight(theme.WeightSemibold).TextColor(p.Text)
					ui.Text(c, row.hint).FontSize(theme.FontSmall).TextColor(p.Text2)
				})
				textButton(c, p, row.action, buttonNormal).Shrink(0).OnClick(row.open)
			})
		}
	})
}
