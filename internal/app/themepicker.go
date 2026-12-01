package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/colortheme"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
)

// themePickerSection renders the Color Theme Gallery and Import & Customize
// card inside Settings > Appearance for workbench.colorTheme.
func (w *Workbench) themePickerSection(c *ui.Context, p *theme.Palette) {
	all := w.themeRegistry().List()
	filtered := filterThemes(all, w.themes.filterCat)
	activeID := w.activeThemeID()

	ui.Column(c).Gap(theme.Space12).AlignItems(ui.Stretch).Children(func() {
		// Filter pills + active theme readout.
		ui.Row(c).Wrap().Gap(theme.Space8).AlignItems(ui.Center).Children(func() {
			filterPills := []Pill{
				{Text: themeStrFilterAll()},
				{Text: themeStrFilterDual()},
				{Text: themeStrFilterDark()},
				{Text: themeStrFilterLight()},
				{Text: themeStrFilterCustom()},
			}
			Pills(c.Key("theme-filter"), themeStrFilterLabel(), &w.themes.filterCat, filterPills)
			ui.Spacer(c)
			if cur, ok := w.themeRegistry().Lookup(activeID); ok {
				ui.Row(c).Gap(theme.Space4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, themeKindIcon(cur.Kind)).FontSize(theme.IconSmall).TextColor(p.Text3)
					ui.Text(c, cur.Name).FontSize(theme.FontSmall).FontWeight(theme.WeightSemibold).TextColor(p.Text2).SingleLine()
				})
			}
		})

		// Theme cards grid.
		if len(filtered) == 0 {
			ui.Column(c).Padding(theme.Space16).Gap(theme.Space4).Radius(theme.RadiusL).
				Background(p.Chrome).Border(theme.Hairline, p.Line).AlignItems(ui.Start).Children(func() {
				ui.Text(c, themeStrEmptyCustomTitle()).FontSize(theme.FontUI).FontWeight(theme.WeightSemibold).TextColor(p.Text)
				ui.Text(c, themeStrEmptyCustomHint()).FontSize(theme.FontSmall).TextColor(p.Text2)
			})
		} else {
			ui.Row(c).Wrap().Gap(theme.Space10).AlignItems(ui.Stretch).Children(func() {
				for _, th := range filtered {
					active := strings.EqualFold(activeID, th.ID)
					w.themeCard(c.Key("theme-"+th.ID), p, th, active)
				}
			})
		}

		// Import & Customize card.
		w.themeImportCard(c.Key("theme-import-card"), p)
	})
}

// themeCard renders one theme card: miniature IDE preview (split Light/Dark
// for dual themes), name, active checkmark, kind/source badges, and Edit/Delete
// actions for user themes.
func (w *Workbench) themeCard(c *ui.Context, p *theme.Palette, th colortheme.Theme, active bool) {
	card := ui.Column(c).Width(theme.ThemeCardWidth).Radius(theme.RadiusL).Background(p.Elev).
		AlignItems(ui.Stretch).Clip()
	if active {
		theme.ShadowTab.On(card.Border(theme.ThemeBorderSelected, p.Accent), p)
	} else {
		card.Border(theme.Hairline, p.Line)
	}

	id := th.ID
	userTheme := th.FilePath != ""
	card.Children(func() {
		// Miniature IDE preview strip (clicking activates the theme).
		prevBtn := ui.ButtonBase(c.Key("preview")).WidthPercent(100).Height(theme.ThemePreviewHeight).
			AlignItems(ui.Stretch).Justify(ui.Start).Clip().Label(th.Name).Selected(active)
		prevBtn.Children(func() {
			if th.Kind == colortheme.KindDual && th.Light != nil && th.Dark != nil {
				lightPal := theme.FromScheme(*th.Light)
				darkPal := theme.FromScheme(*th.Dark)
				ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
					ui.Box(c).Grow(1).MinWidth(0).FillHeight().
						BorderWidth(0, theme.Hairline, 0, 0).BorderColor(lightPal.Line).Children(func() {
						themePreviewMini(c, lightPal, true)
					})
					ui.Box(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
						themePreviewMini(c, darkPal, true)
					})
				})
			} else {
				var scheme colortheme.Scheme
				switch {
				case th.Dark != nil:
					scheme = *th.Dark
				case th.Light != nil:
					scheme = *th.Light
				}
				themePreviewMini(c, theme.FromScheme(scheme), false)
			}
		})
		prevBtn.OnClick(func() { w.setColorTheme(id) })

		// Footer: theme title + badges on the left, Edit/Delete icon buttons on the right.
		ui.Row(c).Padding(theme.Space8, theme.Space10).Gap(theme.Space4).AlignItems(ui.Center).
			BorderWidth(theme.Hairline, 0, 0, 0).BorderColor(p.Line).Children(func() {
			selBtn := ui.ButtonBase(c.Key("select")).Grow(1).MinWidth(0).Justify(ui.Start).
				Radius(theme.RadiusS).Padding(theme.Space2, theme.Space3).Label(th.Name).Selected(active)
			if selBtn.Hovered() || selBtn.Pressed() {
				selBtn.Background(p.Hover)
			}
			selBtn.Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space4).AlignItems(ui.Start).Children(func() {
					ui.Row(c).WidthPercent(100).Gap(theme.Space4).AlignItems(ui.Center).Children(func() {
						nameColor := p.Text
						if active {
							nameColor = p.AccentText
						}
						ui.Text(c, th.Name).FontSize(theme.FontUI).FontWeight(theme.WeightSemibold).
							TextColor(nameColor).SingleLine().MinWidth(0).Shrink(1)
						if active {
							ui.Icon(c, icons.Check).FontSize(theme.IconSmall).TextColor(p.AccentText).Shrink(0)
						}
					})
					ui.Row(c).Gap(theme.Space4).AlignItems(ui.Center).Children(func() {
						themeBadge(c, p, themeKindBadge(th.Kind))
						if src := themeSourceBadge(th); src != "" {
							themeBadge(c, p, src)
						}
					})
				})
			})
			selBtn.OnClick(func() { w.setColorTheme(id) })

			if userTheme {
				tCopy := th
				ui.Row(c).Gap(theme.Space2).Shrink(0).AlignItems(ui.Center).Children(func() {
					IconButton{
						Icon:  icons.Edit,
						Label: themeStrEditTheme(tCopy.Name),
						Size:  Small,
					}.Build(c.Key("edit")).OnClick(func() {
						w.openFile(tCopy.FilePath, false)
					})
					IconButton{
						Icon:   icons.Delete,
						Label:  themeStrDeleteTheme(tCopy.Name),
						Danger: true,
						Size:   Small,
					}.Build(c.Key("delete")).OnClick(func() {
						w.confirmDeleteUserTheme(tCopy)
					})
				})
			}
		})
	})
}

// themePreviewMini renders a miniature IDE preview strip using pal's own
// Base, Chrome, Line, Accent, and syntax colors.
func themePreviewMini(c *ui.Context, pal theme.Palette, compact bool) {
	ui.Column(c).Fill().AlignItems(ui.Stretch).Background(pal.Base).Children(func() {
		// Mini chrome/title strip with accent indicator.
		ui.Row(c).Height(theme.ThemePreviewBarH).Padding(0, theme.Space6).Gap(theme.Space4).
			AlignItems(ui.Center).Background(pal.Chrome).
			BorderWidth(0, 0, theme.Hairline, 0).BorderColor(pal.Line).Children(func() {
			ui.Box(c).Width(theme.ThemePreviewLineShort).Height(theme.ThemePreviewLineH).
				Radius(theme.RadiusFull).Background(pal.Accent)
			if !compact {
				ui.Box(c).Width(theme.ThemePreviewLineMed).Height(theme.ThemePreviewLineH).
					Radius(theme.RadiusFull).Background(pal.Text3)
			}
		})

		// Mini workbench body: sidebar rail + code lines + syntax dots.
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			if !compact {
				ui.Column(c).Width(theme.ThemePreviewRailW).Padding(theme.Space5, theme.Space4).Gap(theme.Space4).
					AlignItems(ui.Center).Background(pal.Chrome).
					BorderWidth(0, theme.Hairline, 0, 0).BorderColor(pal.Line).Children(func() {
					ui.Box(c).Size(theme.ThemeSwatchSize, theme.ThemePreviewLineH).Radius(theme.RadiusFull).Background(pal.Accent)
					ui.Box(c).Size(theme.ThemeSwatchSize, theme.ThemePreviewLineH).Radius(theme.RadiusFull).Background(pal.Text3)
					ui.Box(c).Size(theme.ThemeSwatchSize, theme.ThemePreviewLineH).Radius(theme.RadiusFull).Background(pal.Text3)
				})
			}
			ui.Column(c).Grow(1).MinWidth(0).Padding(theme.Space6).Gap(theme.Space4).
				AlignItems(ui.Start).Justify(ui.SpaceBetween).Children(func() {
				// Miniature syntax-highlighted lines.
				ui.Column(c).Gap(theme.Space3).AlignItems(ui.Start).Children(func() {
					ui.Row(c).Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Width(theme.ThemePreviewLineShort).Height(theme.ThemePreviewLineH).
							Radius(theme.RadiusFull).Background(pal.Syntax.Keyword)
						ui.Box(c).Width(theme.ThemePreviewLineMed).Height(theme.ThemePreviewLineH).
							Radius(theme.RadiusFull).Background(pal.Syntax.Function)
					})
					ui.Row(c).Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
						lineW := theme.ThemePreviewLineLong
						if compact {
							lineW = theme.ThemePreviewLineMed
						}
						ui.Box(c).Width(lineW).Height(theme.ThemePreviewLineH).
							Radius(theme.RadiusFull).Background(pal.Syntax.String)
						if !compact {
							ui.Box(c).Width(theme.ThemePreviewLineShort).Height(theme.ThemePreviewLineH).
								Radius(theme.RadiusFull).Background(pal.Syntax.Type)
						}
					})
				})

				// Four syntax swatch dots.
				ui.Row(c).Gap(theme.Space4).AlignItems(ui.Center).Children(func() {
					for _, dot := range [4]ui.Color{
						pal.Syntax.Keyword,
						pal.Syntax.Function,
						pal.Syntax.String,
						pal.Syntax.Type,
					} {
						ui.Box(c).Size(theme.ThemeSwatchSize, theme.ThemeSwatchSize).
							Radius(theme.RadiusFull).Background(dot)
					}
				})
			})
		})
	})
}

// themeBadge renders a subtle pill badge inside a theme card footer.
func themeBadge(c *ui.Context, p *theme.Palette, text string) {
	ui.Row(c).Height(theme.ThemeBadgeHeight).Padding(0, theme.Space5).AlignItems(ui.Center).
		Radius(theme.RadiusFull).Background(p.Chrome).Border(theme.Hairline, p.Line).Children(func() {
		ui.Text(c, text).FontSize(theme.FontCount).TextColor(p.Text2).SingleLine()
	})
}

// themeImportCard renders the remote import (vscodethemes.com / Marketplace /
// OpenVSX / URL), local file import, custom theme creation, and folder actions.
func (w *Workbench) themeImportCard(c *ui.Context, p *theme.Palette) {
	noUserData := w.opts.UserData == ""
	ui.Column(c).Padding(theme.Space14).Gap(theme.Space10).Radius(theme.RadiusL).
		Background(p.Chrome).Border(theme.Hairline, p.Line).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Gap(theme.Space2).Children(func() {
			ui.Text(c, themeStrImportTitle()).FontSize(theme.FontBody).FontWeight(theme.WeightSemibold).TextColor(p.Text)
			ui.Text(c, themeStrImportHint()).FontSize(theme.FontSmall).TextColor(p.Text2)
		})

		// URL / extension ID import input + primary button.
		ui.Row(c).Wrap().Gap(theme.Space8).AlignItems(ui.Center).Children(func() {
			in := ui.TextInput(c.Key("theme-import-url"), &w.themes.importURL).
				Grow(1).MinWidth(theme.ThemeImportInputMin).
				Placeholder(themeStrImportPlaceholder()).
				Label(themeStrImportURLLabel()).
				Disabled(w.themes.importing || noUserData)
			if in.Submitted() && !w.themes.importing && !noUserData {
				w.importThemeFromURL(w.themes.importURL)
			}
			btnLabel := themeStrImportButton()
			if w.themes.importing {
				btnLabel = themeStrImportingButton()
			}
			canImport := !w.themes.importing && !noUserData && strings.TrimSpace(w.themes.importURL) != ""
			textButton(c.Key("theme-import-btn"), p, btnLabel, buttonPrimary).
				Disabled(!canImport).
				OnClick(func() { w.importThemeFromURL(w.themes.importURL) })
		})

		// Inline error feedback.
		if w.themes.importErr != "" {
			ui.Row(c).Padding(theme.Space6, theme.Space10).Gap(theme.Space6).AlignItems(ui.Center).
				Radius(theme.RadiusM).Background(p.ErrSoft).Border(theme.Hairline, p.Deleted).Children(func() {
				ui.Icon(c, icons.Error).FontSize(theme.IconSmall).TextColor(p.Deleted).Shrink(0)
				ui.Text(c, w.themes.importErr).FontSize(theme.FontSmall).TextColor(p.Deleted).Grow(1).MinWidth(0)
			})
		}

		// Quick actions: local .json/.vsix import, new custom theme, open folder.
		ui.Row(c).Wrap().Gap(theme.Space8).AlignItems(ui.Center).Children(func() {
			textButton(c.Key("theme-import-file"), p, themeStrImportFileButton(), buttonNormal).
				Disabled(w.themes.importing || noUserData).
				OnClick(w.importThemeFromFile)
			textButton(c.Key("theme-create-custom"), p, themeStrCreateCustomButton(), buttonNormal).
				Disabled(noUserData).
				OnClick(w.createCustomTheme)
			textButton(c.Key("theme-open-folder"), p, themeStrOpenFolderButton(), buttonNormal).
				Disabled(noUserData).
				OnClick(w.openThemesFolder)
		})

		// Tip on workbench.colorCustomizations.
		ui.Row(c).Gap(theme.Space6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Info).FontSize(theme.IconSmall).TextColor(p.Text3).Shrink(0)
			ui.Text(c, themeStrCustomizationsTip()).FontSize(theme.FontCaption).TextColor(p.Text3).Grow(1).MinWidth(0)
		})
	})
}

func themeKindBadge(kind colortheme.Kind) string {
	switch kind {
	case colortheme.KindLight:
		return themeStrKindLight()
	case colortheme.KindDark:
		return themeStrKindDark()
	}
	return themeStrKindDual()
}

func themeSourceBadge(th colortheme.Theme) string {
	if th.FilePath == "" {
		return ""
	}
	src := strings.ToLower(strings.TrimSpace(th.Source))
	if strings.Contains(src, "vscode") || strings.Contains(src, "marketplace") ||
		strings.Contains(src, "openvsx") || strings.Contains(src, "vsix") {
		return themeStrSourceVSCode()
	}
	return themeStrSourceCustom()
}

// TODO(i18n): Migrate all themeStr* helpers below to locales/*.json and run `go tool mygo generate`.
func themeStrSettingColorTheme() string { return "Color Theme" }
func themeStrSettingColorThemeHint() string {
	return "Choose a built-in, imported VS Code, or custom color palette for the workbench, editor, and terminal."
}
func themeStrSettingCustomizations() string { return "Color Customizations" }
func themeStrSettingCustomizationsHint() string {
	return "Override individual workbench or syntax colors of the active theme in settings.json."
}
func themeStrFilterLabel() string      { return "Filter color themes" }
func themeStrFilterAll() string        { return "All" }
func themeStrFilterDual() string       { return "Dual" }
func themeStrFilterDark() string       { return "Dark" }
func themeStrFilterLight() string      { return "Light" }
func themeStrFilterCustom() string     { return "Custom" }
func themeStrKindDual() string         { return "Dual" }
func themeStrKindDark() string         { return "Dark" }
func themeStrKindLight() string        { return "Light" }
func themeStrSourceCustom() string     { return "Custom" }
func themeStrSourceVSCode() string     { return "VS Code" }
func themeStrEmptyCustomTitle() string { return "No custom themes yet" }
func themeStrEmptyCustomHint() string {
	return "Import a VS Code theme from vscodethemes.com or a local .json / .vsix file, or create a custom theme below."
}
func themeStrEditTheme(name string) string   { return "Edit " + name + " JSON" }
func themeStrDeleteTheme(name string) string { return "Delete " + name }
func themeStrImportTitle() string            { return "Import & Customize" }
func themeStrImportHint() string {
	return "Paste a vscodethemes.com URL, VS Code Marketplace / OpenVSX link, publisher.extension ID, or direct .json / .vsix URL."
}
func themeStrImportURLLabel() string { return "Theme URL or extension ID" }
func themeStrImportPlaceholder() string {
	return "https://vscodethemes.com/e/publisher.theme/name or publisher.extension"
}
func themeStrImportButton() string       { return "Import" }
func themeStrImportingButton() string    { return "Importing…" }
func themeStrImportFileButton() string   { return "Import .json / .vsix File" }
func themeStrImportFileTitle() string    { return "Import Color Theme" }
func themeStrImportFilterName() string   { return "Color Themes (.json, .vsix)" }
func themeStrCreateCustomButton() string { return "New Custom Theme" }
func themeStrOpenFolderButton() string   { return "Open Themes Folder" }
func themeStrCustomizationsTip() string {
	return "Tip: Fine-tune individual colors anytime with workbench.colorCustomizations in settings.json."
}
func themeStrImportEmptyInput() string {
	return "Enter a theme URL or publisher.extension ID to import."
}
func themeStrNoUserData() string {
	return "User data directory is unavailable."
}
func themeStrImportEmpty() string {
	return "No color themes were found in the imported package."
}
func themeStrImportFailed(msg string) string { return "Theme import failed: " + msg }
func themeStrImported(name string, count int) string {
	if count > 1 {
		return fmt.Sprintf("Imported %d themes and switched to %s", count, name)
	}
	return "Imported theme " + name
}
func themeStrCreateFailed(msg string) string { return "Could not create custom theme: " + msg }
func themeStrCreated(name string) string     { return "Created custom theme " + name }
func themeStrDeleteConfirmTitle(name string) string {
	return "Delete theme \"" + name + "\"?"
}
func themeStrDeleteConfirmBody(file string) string {
	return "This permanently removes " + file + " from your themes folder."
}
func themeStrDeleteFailed(msg string) string { return "Could not delete theme: " + msg }
func themeStrDeleted(name string) string     { return "Deleted theme " + name }
