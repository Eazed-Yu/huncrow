package app

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/acp"
	"github.com/Licoy/huncrow/internal/agents"
	"github.com/Licoy/huncrow/internal/fileicons"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// aiComposer renders the reference strip, multiline message input with send/stop
// button, and bottom options + context usage bar.
func (w *Workbench) aiComposer(c *ui.Context, p *theme.Palette, chat *aiChatSession) {
	ui.Column(c.Key("ai-composer")).Shrink(0).AlignItems(ui.Stretch).
		Padding(theme.Space8, theme.Space10, theme.Space8, theme.Space10).Gap(theme.Space6).
		BorderWidth(theme.Hairline, 0, 0, 0).BorderColor(p.Line).Background(p.Base).Children(func() {
		w.aiRefsStrip(c, p)
		w.aiInputBox(c, p, chat)
		w.aiOptionsBar(c, p, chat)
	})
}

// aiRefsStrip renders the add-current-file button and removable reference chips.
func (w *Workbench) aiRefsStrip(c *ui.Context, p *theme.Palette) {
	curRef, hasCur := w.aiCurrentEditorRef()
	addLabel := locales.AiAddCurrentFile()
	if hasCur && curRef.Kind == agents.RefSelection {
		addLabel = locales.AiAddCurrentSelection()
	}
	root := w.aiRootPath()

	ui.Row(c.Key("ai-refs-strip")).Wrap().Gap(theme.Space4).AlignItems(ui.Center).Children(func() {
		IconButton{
			Icon:     icons.Attach,
			Label:    addLabel,
			Size:     Small,
			Disabled: !hasCur,
		}.Build(c.Key("ai-add-current-ref")).OnClick(w.aiAddCurrentFileRef)

		for i, ref := range w.ai.refs {
			idx := i
			label := ref.Label(root)
			ui.Row(c.Key("ai-ref-chip-"+strconv.Itoa(i))).Height(theme.ChipHeight).
				Padding(0, theme.Space2, 0, theme.Space6).Gap(theme.Space2).AlignItems(ui.Center).
				Radius(theme.RadiusS).Background(p.Chrome).Border(theme.Hairline, p.Line).
				MaxWidth(theme.AIRefChipMaxWidth).Children(func() {
				switch ref.Kind {
				case agents.RefFile:
					if ref.Path != "" {
						ui.Image(c, fileicons.Lookup(filepath.Base(ref.Path), false, false)).
							Size(theme.PathIconSize, theme.PathIconSize).Shrink(0)
					} else {
						ui.Icon(c, icons.OpenFile).FontSize(theme.PathIconSize).TextColor(p.Text3).Shrink(0)
					}
				case agents.RefDir, agents.RefProject:
					ui.Icon(c, icons.Project).FontSize(theme.PathIconSize).TextColor(p.Text3).Shrink(0)
				case agents.RefDiff:
					ui.Icon(c, icons.Diff).FontSize(theme.PathIconSize).TextColor(p.Text3).Shrink(0)
				case agents.RefSelection:
					ui.Icon(c, icons.CodeFile).FontSize(theme.PathIconSize).TextColor(p.Text3).Shrink(0)
				default:
					ui.Icon(c, icons.OpenFile).FontSize(theme.PathIconSize).TextColor(p.Text3).Shrink(0)
				}
				ui.Text(c, label).FontSize(theme.FontCaption).TextColor(p.Text2).
					SingleLine().MinWidth(0).Shrink(1).Tooltip(label)
				IconButton{
					Icon:  icons.Close,
					Label: locales.AiRemoveRef(label),
					Size:  Compact,
				}.Build(c.Key("rm")).OnClick(func() {
					if idx >= 0 && idx < len(w.ai.refs) {
						w.ai.refs = append(w.ai.refs[:idx], w.ai.refs[idx+1:]...)
					}
				})
			})
		}
	})
}

// aiInputBox renders the auto-growing multiline input, optional slash-command
// input hint, send/stop button, and shared @ / completion popup.
func (w *Workbench) aiInputBox(c *ui.Context, p *theme.Palette, chat *aiChatSession) {
	running := chat != nil && chat.status == aiChatRunning
	connecting := chat != nil && chat.status == aiChatConnecting
	ready := chat != nil && chat.status == aiChatReady
	canSend := ready && (strings.TrimSpace(w.ai.draft) != "" || len(w.ai.refs) > 0)

	var commands []acp.Command
	if chat != nil && chat.transcript != nil {
		commands = chat.transcript.Commands
	}
	activeCmd, hasActiveCmd := activeAISlashCommand(w.ai.draft, commands)

	placeholder := locales.AiInputPlaceholder(w.aiActiveAgentName())
	box := ui.Column(c.Key("ai-input-box")).Bind(&w.ai.inputBoxHandle).AlignItems(ui.Stretch).Gap(theme.Space4).
		Padding(theme.Space6, theme.Space6, theme.Space6, theme.Space10).
		Radius(theme.RadiusL).Background(p.Elev).Border(theme.Hairline, p.Line)
	if w.ai.inputHandle.Focused(c) {
		box.BorderColor(p.Accent)
	}
	var selStart, selEnd int
	box.Children(func() {
		if hasActiveCmd && activeCmd.InputHint != "" {
			cmdLabel := "/" + strings.TrimPrefix(strings.TrimSpace(activeCmd.Name), "/")
			ui.Row(c.Key("ai-cmd-hint")).Gap(theme.Space6).AlignItems(ui.Center).
				Padding(0, theme.Space4, theme.Space2, 0).
				BorderWidth(0, 0, theme.Hairline, 0).BorderColor(p.Line).Children(func() {
				ui.Text(c, cmdLabel).Font(theme.CodeFont).FontSize(theme.FontCaption).
					TextColor(p.AccentText).SingleLine().Shrink(0)
				ui.Text(c, activeCmd.InputHint).FontSize(theme.FontCaption).
					TextColor(p.Text3).SingleLine().MinWidth(0).Grow(1).Tooltip(activeCmd.InputHint)
			})
		}
		ui.Row(c).AlignItems(ui.End).Gap(theme.Space4).Children(func() {
			in := ui.TextAreaBase(c.Key("ai-input"), &w.ai.draft).Bind(&w.ai.inputHandle).
				Grow(1).MinWidth(0).Lines(theme.AIInputMinLines, theme.AIInputMaxLines).
				MaxHeight(theme.AIInputMaxHeight).Padding(theme.Space2, theme.ScrollbarGutter, theme.Space2, 0).
				FontSize(theme.FontUI).TextColor(p.Text).
				Placeholder(placeholder).PlaceholderColor(p.Text3).Label(locales.AiInputLabel())
			in.OnTextKey(w.aiInputTextKey)
			if edit := w.ai.comp.pendingEdit; edit != nil {
				w.ai.comp.pendingEdit = nil
				in.ReplaceText(edit.startRune, edit.endRune, edit.replacement)
			}
			if w.ai.insertNewline {
				w.ai.insertNewline = false
				start, end := in.TextSelection()
				in.ReplaceText(start, end, "\n")
			}
			selStart, selEnd = in.TextSelection()
			for _, k := range w.keyIdx.aiInput {
				kp := k
				w.ai.inputHandle.OnShortcut(c, kp.mods, kp.key, func() { w.pressAIInput(kp.km) })
			}
			if w.ai.focusInput {
				w.ai.focusInput = false
				w.ai.inputHandle.Focus(c)
			}

			if running || connecting {
				IconButton{
					Icon:   icons.Stop,
					Label:  locales.AiStopButton(),
					Keys:   w.shortcut("ai.cancel"),
					Danger: true,
				}.Build(c.Key("ai-stop")).OnClick(w.aiCancel)
			} else {
				IconButton{
					Icon:     icons.Send,
					Label:    locales.AiSendButton(),
					Keys:     w.shortcut("ai.send"),
					On:       canSend,
					Disabled: !canSend,
				}.Build(c.Key("ai-send")).OnClick(func() {
					w.aiSend(w.ai.draft)
				})
			}
		})
	})

	w.syncAICompletion(w.ai.inputHandle.FocusWithin(c), w.ai.draft, selStart, selEnd, chat)
	w.aiCompletionOverlay(c, p, box)
}

// aiOptionsBar renders the model, thought level, permission mode dropdowns,
// the "More Options" overflow menu, and context token usage.
func (w *Workbench) aiOptionsBar(c *ui.Context, p *theme.Palette, chat *aiChatSession) {
	if chat == nil || chat.transcript == nil {
		return
	}
	optModel := buildAIOptionsModel(chat.transcript.Options)
	usageText := formatAIUsageShort(chat.transcript.Usage)
	hasOptions := optModel.Model != nil || optModel.ThoughtLevel != nil || optModel.Mode != nil || len(optModel.More) > 0
	if !hasOptions && usageText == "" {
		return
	}
	interactive := chat.status == aiChatReady || chat.status == aiChatRunning

	ui.Row(c.Key("ai-options-bar")).Gap(theme.Space4).AlignItems(ui.Center).Children(func() {
		ui.Row(c).MinWidth(0).Grow(1).Gap(theme.Space4).AlignItems(ui.Center).Wrap().Children(func() {
			if optModel.Model != nil {
				w.aiOptionDropdown(c, p, "ai-opt-model", locales.AiOptionModel(), *optModel.Model, interactive)
			}
			if optModel.ThoughtLevel != nil {
				w.aiOptionDropdown(c, p, "ai-opt-thought", locales.AiOptionThoughtLevel(), *optModel.ThoughtLevel, interactive)
			}
			if optModel.Mode != nil {
				w.aiOptionDropdown(c, p, "ai-opt-mode", locales.AiOptionMode(), *optModel.Mode, interactive)
			}
			if len(optModel.More) > 0 {
				moreOpts := optModel.More
				moreBtn := IconButton{
					Icon:     icons.Options,
					Label:    locales.AiOptionMore(),
					Size:     Small,
					Disabled: !interactive,
				}.Build(c.Key("ai-opt-more"))
				w.popupMenu(c, p, moreBtn, popupMenuOptions{
					ID:           "ai-opt-more-menu",
					At:           ui.AnchorTopStart,
					Self:         ui.AnchorBottomStart,
					MarginBottom: theme.Space4,
					MaxHeight:    theme.AIOptionMenuMaxHeight,
				}, func() []menuEntry {
					return w.aiMoreOptionEntries(moreOpts)
				})
			}
		})
		if usageText != "" {
			tip := formatAIUsageTooltip(chat.transcript.Usage)
			ui.Text(c, usageText).Font(theme.CodeFont).FontSize(theme.FontCaption).
				TextColor(p.Text3).SingleLine().Shrink(0).Tooltip(tip)
		}
	})
}

func (w *Workbench) aiOptionDropdown(c *ui.Context, p *theme.Palette, id, fallbackLabel string, opt acp.ConfigOption, enabled bool) {
	valueLabel := aiOptionCurrentLabel(opt)
	if valueLabel == "" {
		valueLabel = fallbackLabel
	}
	title := opt.Name
	if title == "" {
		title = fallbackLabel
	}
	tip := title + ": " + valueLabel
	if opt.Description != "" {
		tip += "\n" + opt.Description
	}

	open := !w.menu.ctx && w.menu.id == id
	btn := ui.ButtonBase(c.Key(id)).Height(theme.AISelectorHeight).
		Padding(0, theme.Space6).Gap(theme.Space3).Radius(theme.RadiusS).
		MaxWidth(theme.AISelectorMaxWidth).MinWidth(0).Shrink(1).Justify(ui.Start).
		Role(ui.RolePopUpButton).Label(title).Description(valueLabel).Tooltip(tip)
	setButtonDisabled(btn, !enabled)
	if enabled && (btn.Hovered() || btn.Pressed() || open) {
		btn.Background(p.Hover)
	}
	textColor := p.Text2
	if !enabled {
		textColor = p.Text3
	}
	btn.Children(func() {
		ui.Text(c, valueLabel).FontSize(theme.FontCaption).TextColor(textColor).SingleLine().MinWidth(0).Shrink(1)
		ui.Icon(c, icons.ChevronDown).FontSize(theme.PathIconSize).TextColor(p.Text3).Shrink(0)
	})
	w.popupMenu(c, p, btn, popupMenuOptions{
		ID:           id,
		At:           ui.AnchorTopStart,
		Self:         ui.AnchorBottomStart,
		MarginBottom: theme.Space4,
		MaxHeight:    theme.AIOptionMenuMaxHeight,
	}, func() []menuEntry {
		return w.aiOptionMenuEntries(opt)
	})
}

func (w *Workbench) aiOptionMenuEntries(opt acp.ConfigOption) []menuEntry {
	rows := flattenAIOptionRows(opt)
	entries := make([]menuEntry, 0, len(rows))
	optionID := opt.ID
	for i, row := range rows {
		if row.IsHeader {
			entries = append(entries, menuEntry{
				Key:    "hdr-" + strconv.Itoa(i),
				Header: true,
				Label:  row.Header,
			})
			continue
		}
		ch := row.Choice
		val := ch.Value
		entries = append(entries, menuEntry{
			Key:      "opt-" + strconv.Itoa(i) + "-" + val,
			Label:    ch.Name,
			Subtitle: ch.Description,
			Tooltip:  ch.Description,
			Checked:  ch.Selected,
			Selected: ch.Selected,
			Do:       func() { w.aiSetOption(optionID, val) },
		})
	}
	return entries
}

func (w *Workbench) aiMoreOptionEntries(opts []acp.ConfigOption) []menuEntry {
	entries := make([]menuEntry, 0, len(opts))
	for _, opt := range opts {
		label := opt.Name
		if label == "" {
			label = opt.ID
		}
		entries = append(entries, menuEntry{
			Key:     "more-" + opt.ID,
			Label:   label,
			Note:    aiOptionCurrentLabel(opt),
			Tooltip: opt.Description,
			Sub:     w.aiOptionMenuEntries(opt),
		})
	}
	return entries
}
