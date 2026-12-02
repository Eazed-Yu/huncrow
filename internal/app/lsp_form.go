package app

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/lsp"
	"github.com/Licoy/huncrow/internal/shellenv"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type lspServerForm struct {
	dialog   *formDialog
	draft    *lspServerDraft
	defaults lsp.ServerSpec
	check    lspCommandCheck
}

func (w *Workbench) openLSPServerForm(oldName string) {
	defaults := lspServerDefaults(oldName)
	draft := newLSPServerDraft(oldName, lspUserServer(w.set.LSPServers, defaults, oldName))
	d := &formDialog{
		id: "lsp-server-form", title: locales.LspServerAdd(), primary: locales.ActionSave(), wide: true, noEnterSubmit: true,
	}
	if oldName != "" {
		d.title = locales.LspServerEdit(oldName)
	}
	f := lspServerForm{dialog: d, draft: draft, defaults: defaults}
	d.body = func(c *ui.Context, p *theme.Palette, _ *formDialog) { f.body(c, p, w) }
	d.rules = []formRule{{check: func() string {
		_, _, message := draft.validate(oldName, w.set.LSPServers)
		return message
	}}}
	d.cancel = func() { f.check.clear(d) }
	d.submit = func() {
		name, entry, message := draft.validate(oldName, w.set.LSPServers)
		if message == "" {
			w.dismissForm(d)
			w.saveLSPServer(defaults, oldName, name, &entry)
		}
	}
	w.showForm(d)
}

func (f *lspServerForm) body(c *ui.Context, p *theme.Palette, w *Workbench) {
	d, draft := f.dialog, f.draft
	setupDialogScroll(c.Key("lsp-form-scroll")).Shrink(1).Gap(theme.Space8).Children(func() {
		if !f.defaults.Builtin {
			lspFormField(c.Key("name-field"), p, locales.LspServerName(), "", func() {
				d.input(c.Key("lsp-form-name"), p, locales.LspServerName(), &draft.name, true).
					OnChange(func() { d.edit(nil) })
			})
		}
		f.commandField(c.Key("command-field"), p, w)
		languageExample := locales.LspServerLanguagesPlaceholder()
		if f.defaults.Builtin {
			languageExample = strings.Join(f.defaults.Languages, ", ")
		}
		f.tokenField(c.Key("languages-field"), p, lspTokenField{
			key: "lsp-form-languages", label: locales.LspServerLanguages(), example: languageExample, draft: &draft.languages,
		})
		fileTypesHint := ""
		if f.defaults.Builtin {
			fileTypesHint = locales.LspServerDefaultFileTypes(strings.Join(slices.Sorted(maps.Keys(f.defaults.FileTypes)), ", "))
		}
		f.tokenField(c.Key("file-types-field"), p, lspTokenField{
			key: "lsp-form-file-types", label: locales.LspServerFileTypes(), example: locales.LspServerFileTypesPlaceholder(),
			hint: fileTypesHint, draft: &draft.fileTypes,
		})
		d.check(c.Key("lsp-form-enabled"), p, locales.LspServerEnabled(), &draft.enabled, false)
		f.advancedFields(c.Key("advanced-fields"), p)
	})
}

func (f *lspServerForm) commandField(c *ui.Context, p *theme.Palette, w *Workbench) {
	d := f.dialog
	if f.check.message != "" && f.check.input != f.checkInput(w) {
		f.check.clear(d)
	}
	lspFormField(c, p, locales.LspServerCommand(), "", func() {
		ui.Row(c).Gap(theme.Space6).AlignItems(ui.Center).Children(func() {
			command := d.input(c.Key("lsp-form-command"), p, locales.LspServerCommand(), &f.draft.command, f.defaults.Builtin).
				Font(theme.CodeFont).Placeholder(shellenv.JoinCommandLine(w.lspDefaultCommand(f.defaults)))
			command.OnChange(func() { d.edit(nil) })
			IconButton{Icon: icons.Search, Label: locales.LspCheckCommand(), Framed: true}.
				Build(c.Key("lsp-form-check")).OnClick(func() { f.checkCommand(w) })
		})
		if f.check.message != "" {
			ui.Text(c.Key("lsp-form-check-result"), f.check.message).FontSize(theme.FontSmall).TextColor(p.Text2).Selectable()
		}
		if f.check.hint != "" {
			services, hint := c.Services(), f.check.hint
			ui.Row(c).Gap(theme.Space6).Children(func() {
				ui.Text(c, hint).Grow(1).MinWidth(0).Font(theme.CodeFont).FontSize(theme.FontSmall).TextColor(p.Text2).Selectable()
				IconButton{Icon: icons.Copy, Label: locales.ActionCopyCommand()}.Build(c.Key("lsp-form-copy-install")).
					OnClick(func() {
						services.WriteClipboard(hint)
						w.toast(locales.LspCommandCopied())
					})
			})
		}
	})
}

func (f *lspServerForm) advancedFields(c *ui.Context, p *theme.Palette) {
	draft := f.draft
	row := ui.ButtonBase(c.Key("lsp-form-advanced")).Justify(ui.Start).Gap(theme.Space6).
		Height(theme.ButtonHeight).Radius(theme.RadiusS).Padding(0, theme.Space6).
		Role(ui.RoleButton).Label(locales.LspServerAdvanced()).Expanded(draft.advanced).Cursor(ui.CursorPointer)
	if row.Hovered() || row.Pressed() {
		row.Background(p.Hover)
	}
	row.Children(func() {
		icon := icons.ChevronRight
		if draft.advanced {
			icon = icons.ChevronDown
		}
		ui.Icon(c, icon).FontSize(theme.IconSmall).TextColor(p.Text2)
		ui.Text(c, locales.LspServerAdvanced()).FontSize(theme.FontUI).FontWeight(theme.WeightSemibold).TextColor(p.Text)
	})
	row.OnClick(func() { draft.advanced = !draft.advanced })
	if !draft.advanced {
		return
	}
	f.tokenField(c.Key("root-markers-field"), p, lspTokenField{
		key: "lsp-form-root-markers", label: locales.LspServerRootMarkers(),
		example: strings.Join(f.defaults.RootMarkers, ", "), hint: locales.LspServerRootMarkersHint(), draft: &draft.rootMarkers,
	})
	envHint := locales.LspServerEnvHint()
	if draft.legacyEnv != nil {
		envHint = locales.LspServerEnvLegacy()
	}
	f.textArea(c.Key("env-field"), p, lspTextArea{
		key: "lsp-form-env", label: locales.LspServerEnv(), hint: envHint, value: &draft.env, readOnly: draft.legacyEnv != nil,
	})
	f.textArea(c.Key("init-options-field"), p, lspTextArea{
		key: "lsp-form-init-options", label: locales.LspServerInitOptions(), hint: locales.LspServerInitOptionsHint(), value: &draft.initOptions,
	})
	f.textArea(c.Key("settings-field"), p, lspTextArea{
		key: "lsp-form-settings", label: locales.LspServerSettings(), hint: locales.LspServerSettingsHint(), value: &draft.settings,
	})
}

func lspFormField(c *ui.Context, p *theme.Palette, label, hint string, build func()) {
	ui.Column(c).AlignItems(ui.Stretch).Gap(theme.Space4).Children(func() {
		ui.Text(c, label).FontSize(theme.FontSmall).TextColor(p.Text2)
		build()
		if hint != "" {
			ui.Text(c, hint).FontSize(theme.FontSmall).TextColor(p.Text2)
		}
	})
}

type lspTokenField struct {
	key, label, example, hint string
	draft                     *lspTokenDraft
}

func (f *lspServerForm) tokenField(c *ui.Context, p *theme.Palette, t lspTokenField) {
	lspFormField(c, p, t.label, t.hint, func() {
		ui.TokenField(c.Key(t.key), &t.draft.tokens, nil).Placeholder(t.example).Label(t.label).
			Query(&t.draft.query).OnChange(func() { f.dialog.edit(nil) })
	})
}

type lspTextArea struct {
	key, label, hint string
	value            *string
	readOnly         bool
}

func (f *lspServerForm) textArea(c *ui.Context, p *theme.Palette, a lspTextArea) {
	lspFormField(c, p, a.label, a.hint, func() {
		ui.TextAreaBase(c.Key(a.key), a.value).Height(theme.LSPFormAreaHeight).
			Font(theme.CodeFont).FontSize(theme.FontUI).TextColor(p.Text).CaretColor(p.Accent).
			Padding(theme.Space6, theme.Space8).Radius(theme.RadiusM).Background(p.Base).Border(theme.Hairline, p.Line).
			ReadOnly(a.readOnly).Label(a.label).OnChange(func() { f.dialog.edit(nil) })
	})
}

type lspCommandCheckInput struct {
	command, env   string
	lspGen         uint64
	defaultCommand string
}

type lspCommandCheck struct {
	input         lspCommandCheckInput
	cancel        context.CancelFunc
	message, hint string
}

func (check *lspCommandCheck) clear(d *formDialog) {
	d.generation++
	if check.cancel != nil {
		check.cancel()
	}
	*check = lspCommandCheck{}
}

func (f *lspServerForm) checkInput(w *Workbench) lspCommandCheckInput {
	return lspCommandCheckInput{
		command: f.draft.command, env: f.draft.env, lspGen: w.lsp.gen,
		defaultCommand: shellenv.JoinCommandLine(w.lspDefaultCommand(f.defaults)),
	}
}

func lspCommandCheckCurrent(current, original *formDialog, generation uint64, latest, checked lspCommandCheckInput) bool {
	return current == original && original.open && original.generation == generation && latest == checked
}

func (f *lspServerForm) checkCommand(w *Workbench) {
	d := f.dialog
	f.check.clear(d)
	spec, message := f.commandToCheck(w.lspDefaultCommand(f.defaults))
	if message != "" {
		f.check = lspCommandCheck{input: f.checkInput(w), message: message}
		return
	}
	input, gen, env := f.checkInput(w), d.generation, slices.Clone(w.lspEnvironment())
	ctx, cancel := context.WithCancel(w.ctx)
	f.check = lspCommandCheck{input: input, cancel: cancel, message: locales.LspCheckingCommand()}
	go func() {
		defer cancel()
		if ctx.Err() != nil {
			return
		}
		path, err := lsp.LookCommand(env, spec)
		if ctx.Err() != nil {
			return
		}
		w.updateLive(func() {
			if lspCommandCheckCurrent(w.form, d, gen, f.checkInput(w), input) {
				f.check.message = locales.LspCommandFound(path)
				if err != nil {
					f.check.message = locales.LspCommandNotFound(spec.Command[0])
					f.check.hint = spec.InstallHint
				}
			}
		})
	}()
}

func (f *lspServerForm) commandToCheck(defaultCommand []string) (lsp.ServerSpec, string) {
	draft := f.draft
	command, err := shellenv.SplitCommandLine(draft.command)
	switch {
	case err != nil:
		return lsp.ServerSpec{}, locales.LspInvalidCommandLine()
	case len(command) == 0:
		command = defaultCommand
	}
	if len(command) == 0 || slices.Contains(command, "") {
		return lsp.ServerSpec{}, locales.LspCommandRequired()
	}
	env, valid := draft.environment()
	if !valid {
		return lsp.ServerSpec{}, locales.LspInvalidEnv()
	}
	spec := lsp.ServerSpec{Command: command, Env: lspEnvEntries(env), InstallHint: f.defaults.InstallHint}
	return spec, ""
}
