package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func (w *Workbench) updateSettingsStatus(c *ui.Context, p *theme.Palette) {
	u := w.opts.Updates
	lastCheck := locales.SettingsUpdateNotChecked()
	var available string
	if u != nil {
		if last := u.LastCheck(); !last.IsZero() {
			lastCheck = locales.SettingsUpdateLastCheck(relTime(last.Local(), time.Now(), time.DateOnly))
		}
		available = u.Available()
	}
	ui.Row(c).AlignItems(ui.Start).Gap(theme.Space16).Padding(theme.Space12, 0).
		BorderWidth(0, 0, theme.Hairline, 0).BorderColor(p.Line).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space4).Children(func() {
			ui.Text(c, locales.SettingsUpdateCurrentVersion(w.opts.AppVersion)).FontSize(theme.FontBody).
				FontWeight(theme.WeightSemibold).TextColor(p.Text)
			ui.Text(c, lastCheck).FontSize(theme.FontSmall).TextColor(p.Text2)
			if available != "" {
				ui.Text(c, locales.UpdateVersionAvailable(available)).FontSize(theme.FontSmall).TextColor(p.AccentText)
			}
			if u == nil || !u.Enabled() {
				ui.Text(c, locales.SettingsUpdateUnsupported()).FontSize(theme.FontSmall).TextColor(p.Text2)
			}
		})
		textButton(c.Key("check-now"), p, locales.SettingsUpdateCheckNow(), buttonPrimary).Shrink(0).
			OnClick(func() { w.run(actionCheckUpdates) })
	})
}

func (w *Workbench) aboutSettings(c *ui.Context, p *theme.Palette) {
	ui.Column(c).Padding(theme.Space12, 0).Gap(theme.Space12).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Gap(theme.Space16).Children(func() {
			ui.Image(c, icons.Logo).Size(theme.WelcomeLogoSize, theme.WelcomeLogoSize).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space4).Children(func() {
				ui.Text(c, locales.AppName()).FontSize(theme.FontTitle).FontWeight(theme.WeightSemibold).TextColor(p.Text)
				ui.Text(c, locales.SettingsAboutVersion(w.opts.AppVersion)).FontSize(theme.FontSmall).TextColor(p.Text2)
			})
		})
		ui.Text(c, locales.SettingsAboutDescription()).FontSize(theme.FontBody).TextColor(p.Text2)
		ui.Column(c).Gap(theme.Space2).AlignItems(ui.Stretch).Children(func() {
			w.aboutLink(c.Key("repository"), p, menuActionGitHubRepo(), huncrowRepoURL, icons.Branch)
			w.aboutLink(c.Key("report-issue"), p, locales.SettingsReportIssue(), huncrowIssuesURL, icons.Bug)
			w.aboutLink(c.Key("license"), p, locales.SettingsLicense(), huncrowLicenseURL, icons.License)
		})
	})
}

func (w *Workbench) aboutLink(c *ui.Context, p *theme.Palette, label, url string, icon *ui.SVG) {
	b := ui.ButtonBase(c).Height(theme.SettingsNavItemH).Padding(0, theme.Space8).Gap(theme.Space8).
		Radius(theme.RadiusS).Label(label).Role(ui.RoleLink).Cursor(ui.CursorPointer)
	if b.Hovered() || b.Pressed() {
		b.Background(p.Hover)
	}
	b.Children(func() {
		ui.Icon(c, icon).FontSize(theme.IconSize).TextColor(p.Text2).Shrink(0)
		ui.Text(c, label).FontSize(theme.FontUI).TextColor(p.Text).Grow(1).MinWidth(0).SingleLine()
		ui.Icon(c, icons.ExternalLink).FontSize(theme.IconSmall).TextColor(p.Text3).Shrink(0)
	})
	b.OnClick(func() { w.services.OpenURL(url) })
}
