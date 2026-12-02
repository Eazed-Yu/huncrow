package app

import (
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/lsp"
	"github.com/Licoy/huncrow/internal/settings"
	"github.com/Licoy/huncrow/internal/shellenv"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func lspServersMatch(user map[string]settings.LSPServer, matches func(...string) bool) bool {
	for _, spec := range lsp.Specs(user) {
		if matches(spec.Name) || matches(spec.Languages...) || matches(slices.Collect(maps.Keys(spec.FileTypes))...) {
			return true
		}
	}
	return false
}

func (w *Workbench) lspServersControl(c *ui.Context, p *theme.Palette) {
	ui.Column(c).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Gap(theme.Space4).Justify(ui.End).Children(func() {
			IconButton{Icon: icons.Add, Label: locales.LspServerAdd()}.
				Build(c.Key("lsp-add")).OnClick(func() { w.openLSPServerForm("") })
			IconButton{Icon: icons.CodeFile, Label: locales.ActionEditInSettingsJSON(), Disabled: w.opts.UserData == ""}.
				Build(c.Key("lsp-open-json")).OnClick(w.openSettings)
		})
		for _, spec := range w.lspSpecs() {
			w.lspServerRow(c, p, spec)
		}
	})
}

func (w *Workbench) lspServerRow(c *ui.Context, p *theme.Palette, spec lsp.ServerSpec) {
	key := "lsp-server-" + spec.Name
	var busy bool
	if s := w.lsp.install; s != nil {
		_, busy = s.jobs[spec.Name]
	}
	// Siblings, not children, of the row button: a button's subtree is one
	// accessible element, so nested controls would be unreachable.
	ui.Row(c.Key(key + "-row")).Gap(theme.Space10).AlignItems(ui.Center).Children(func() {
		row := ui.ButtonBase(c.Key(key)).Grow(1).MinWidth(0).Justify(ui.Start).Gap(theme.Space10).AlignItems(ui.Center).
			Padding(theme.Space6, theme.Space8).Radius(theme.RadiusM).Role(ui.RoleButton).Label(locales.LspServerEdit(spec.Name))
		setButtonDisabled(row, busy).DimDisabled(false)
		if !busy && (row.Hovered() || row.Pressed()) {
			row.Background(p.Hover)
		}
		row.Children(func() {
			w.lspServerSummary(c.Key("summary"), p, spec)
			if status, color := w.lspServerStatus(p, spec); status != "" {
				ui.Text(c.Key(key+"-status"), status).FontSize(theme.FontSmall).TextColor(color).SingleLine().Shrink(0)
			}
		})
		row.OnClick(func() { w.openLSPServerForm(spec.Name) })
		w.lspInstallButtons(c, spec, key)
		enabled := !spec.Disabled
		setButtonDisabled(ui.Switch(c.Key(key+"-enabled"), &enabled).Label(locales.LspServerEnable(spec.Name)), busy).
			OnClick(func() {
				defaults := lspServerDefaults(spec.Name)
				entry := lspUserServer(w.set.LSPServers, defaults, spec.Name)
				entry.Disabled = !enabled
				w.saveLSPServer(defaults, spec.Name, spec.Name, &entry)
			})
		switch {
		case spec.Builtin && spec.Overridden:
			IconButton{Icon: icons.Discard, Label: locales.LspServerReset(), Disabled: busy}.
				Build(c.Key(key + "-reset")).OnClick(func() { w.saveLSPServer(lspServerDefaults(spec.Name), spec.Name, spec.Name, nil) })
		case !spec.Builtin:
			IconButton{Icon: icons.Delete, Label: locales.ActionDelete(), Danger: true}.
				Build(c.Key(key + "-delete")).OnClick(func() { w.confirmDeleteLSPServer(spec.Name) })
		default:
			ui.Box(c).Width(theme.IconButtonSmall).Shrink(0)
		}
	})
}

func (w *Workbench) lspServerSummary(c *ui.Context, p *theme.Palette, spec lsp.ServerSpec) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space2).Children(func() {
		ui.Row(c).Gap(theme.Space6).Children(func() {
			ui.Text(c, spec.Name).FontSize(theme.FontUI).FontWeight(theme.WeightSemibold).TextColor(p.Text).SingleLine().MinWidth(0)
			if spec.Overridden {
				ui.Text(c, locales.LspServerModified()).FontSize(theme.FontSmall).TextColor(p.Text2).Shrink(0)
			} else if !spec.Builtin {
				ui.Text(c, locales.LspServerCustom()).FontSize(theme.FontSmall).TextColor(p.Text2).Shrink(0)
			}
		})
		languages := strings.Join(spec.Languages, ", ")
		summary := languages
		if len(spec.FileTypes) > 0 {
			summary = locales.LspServerSummary(languages, strings.Join(slices.Sorted(maps.Keys(spec.FileTypes)), ", "))
		}
		ui.Text(c, summary).FontSize(theme.FontSmall).TextColor(p.Text2).SingleLine()
		if len(spec.Command) > 0 {
			ui.Text(c, shellenv.JoinCommandLine(spec.Command)).Font(theme.CodeFont).
				FontSize(theme.FontSmall).TextColor(p.Text2).SingleLine()
		}
		w.lspInstallDetails(c, p, spec)
	})
}

func (w *Workbench) lspServerStatus(p *theme.Palette, spec lsp.ServerSpec) (string, ui.Color) {
	switch {
	case spec.Disabled:
		return locales.LspServerDisabled(), p.Text2
	case !spec.Builtin && len(spec.Command) == 0:
		return locales.LspServerNoCommand(), p.Warning
	case w.ws == nil || !w.set.LSPEnabled:
		return "", p.Text2
	}
	state := lsp.Stopped
	if i := slices.IndexFunc(w.lsp.statuses, func(status lsp.ServerStatus) bool { return status.Name == spec.Name }); i >= 0 {
		state = w.lsp.statuses[i].State
	}
	switch state {
	case lsp.Ready:
		return locales.LspServerRunning(), p.Added
	case lsp.Starting:
		return locales.LspServerStarting(), p.AccentText
	case lsp.Missing:
		return locales.LspServerMissing(), p.Warning
	case lsp.Crashed:
		return locales.LspServerCrashed(), p.Deleted
	default:
		return locales.LspServerStopped(), p.Text2
	}
}

func (w *Workbench) confirmDeleteLSPServer(name string) {
	w.ask = &askRequest{
		title: locales.LspServerDeleteConfirm(name), confirm: locales.ActionDelete(), danger: true, open: true,
		do: func() { w.saveLSPServer(lsp.ServerSpec{}, name, name, nil) },
	}
}

func (w *Workbench) saveLSPServer(defaults lsp.ServerSpec, old, name string, entry *settings.LSPServer) {
	defaults.Command = w.lspDefaultCommand(defaults)
	w.set.LSPServers = lspServerSettings(w.set.LSPServers, defaults, old, name, entry)
	w.commitSettings()
}
