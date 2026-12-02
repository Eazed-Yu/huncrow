package app

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	mygomd "github.com/egoist/mygo/ui/markdown"

	"github.com/Licoy/huncrow/internal/acp"
	"github.com/Licoy/huncrow/internal/agents"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// aiMarkdownTheme returns a cached AI chat Markdown theme (normal or muted for
// thought blocks) whose syntax highlighting matches the active editor theme.
func (w *Workbench) aiMarkdownTheme(p *theme.Palette, muted bool) *mygomd.Theme {
	cf := w.codeFont()
	if w.ai.mdThemeNormal == nil || w.ai.mdThemeDark != p.Dark || w.ai.mdThemeFont != cf.Family ||
		w.ai.mdThemeVer != w.themes.version || w.ai.mdThemePal != *p {
		w.ai.mdThemeDark = p.Dark
		w.ai.mdThemeFont = cf.Family
		w.ai.mdThemeVer = w.themes.version
		w.ai.mdThemePal = *p
		w.ai.mdThemeNormal = theme.AIMarkdown(p, theme.FontBody, cf.Family, false)
		w.ai.mdThemeMuted = theme.AIMarkdown(p, theme.FontSmall, cf.Family, true)
	}
	if muted {
		return w.ai.mdThemeMuted
	}
	return w.ai.mdThemeNormal
}

var aiStreamReveal = mygomd.Reveal{Unit: mygomd.AtOnce}

// aiEntryMarkdownOpts returns cached markdown.Options for transcript entry idx,
// updating its cached payload only when entry.Rev or streaming state changes.
func (w *Workbench) aiEntryMarkdownOpts(p *theme.Palette, chat *aiChatSession, idx int, rev uint64, text string, streaming, muted bool) *mygomd.Options {
	if chat.mdCache == nil {
		chat.mdCache = make(map[int]*aiMarkdownEntryCache)
	}
	entry := chat.mdCache[idx]
	if entry == nil {
		entry = &aiMarkdownEntryCache{
			opts: &mygomd.Options{
				Reveal: &aiStreamReveal,
				OnLink: w.aiHandleMarkdownLink,
			},
		}
		chat.mdCache[idx] = entry
	}
	if entry.rev != rev || entry.streaming != streaming {
		entry.rev = rev
		entry.text = text
		entry.streaming = streaming
	}
	entry.opts.Theme = w.aiMarkdownTheme(p, muted)
	entry.opts.OnLink = w.aiHandleMarkdownLink
	return entry.opts
}

func (w *Workbench) aiTranscriptEntry(c *ui.Context, p *theme.Palette, chat *aiChatSession, idx int, entry *agents.Entry, streaming bool) {
	switch entry.Kind {
	case agents.EntryUser:
		w.aiUserMessage(c, p, idx, entry)
	case agents.EntryAgent:
		w.aiAgentMessage(c, p, chat, idx, entry, streaming)
	case agents.EntryThought:
		w.aiThoughtEntry(c, p, chat, idx, entry, streaming)
	case agents.EntryTool:
		if entry.Tool != nil {
			w.aiToolCard(c, p, chat, idx, entry.Tool)
		}
	}
}

// aiUserMessage renders a user turn as a restrained tinted bubble with optional
// resource reference chips.
func (w *Workbench) aiUserMessage(c *ui.Context, p *theme.Palette, idx int, entry *agents.Entry) {
	ui.Row(c.Key("ai-user-" + strconv.Itoa(idx))).Justify(ui.End).MinWidth(0).Children(func() {
		ui.Column(c).MaxWidthPercent(theme.AIUserBubbleMaxPercent).MinWidth(0).
			Padding(theme.Space8, theme.Space10).Gap(theme.Space6).
			Radius(theme.RadiusL).Background(p.AIMessageBg()).Border(theme.Hairline, p.Line).
			AlignItems(ui.Stretch).Children(func() {
			if len(entry.Blocks) > 0 {
				var chips []struct {
					label string
					uri   string
				}
				for _, b := range entry.Blocks {
					if label, uri, ok := aiBlockRefLabel(b); ok {
						chips = append(chips, struct{ label, uri string }{label, uri})
					}
				}
				if len(chips) > 0 {
					ui.Row(c).Wrap().Gap(theme.Space4).Children(func() {
						for ci, chip := range chips {
							ch := chip
							el := ui.ButtonBase(c.Key("ai-user-ref-"+strconv.Itoa(ci))).
								Height(theme.ChipHeight).Padding(0, theme.Space6).Gap(theme.Space4).
								Radius(theme.RadiusS).Background(p.Base).Border(theme.Hairline, p.Line).
								MaxWidth(theme.AIRefChipMaxWidth).Label(ch.label)
							if ch.uri != "" {
								el.Cursor(ui.CursorPointer).Tooltip(ch.label)
								if el.Hovered() || el.Pressed() {
									el.Background(p.Hover.Over(p.Base))
								}
								el.OnClick(func() { w.aiHandleMarkdownLink(ch.uri) })
							} else {
								el.Cursor(ui.CursorDefault)
							}
							el.Children(func() {
								ui.Icon(c, icons.OpenFile).FontSize(theme.PathIconSize).TextColor(p.Text3).Shrink(0)
								ui.Text(c, ch.label).FontSize(theme.FontCaption).TextColor(p.Text2).
									SingleLine().MinWidth(0).Shrink(1)
							})
						}
					})
				}
			}
			if entry.Text != "" {
				ui.Column(c).Selectable().MinWidth(0).Children(func() {
					ui.Text(c, entry.Text).FontSize(theme.FontBody).TextColor(p.Text).MinWidth(0)
				})
			}
		})
	})
}

func aiBlockRefLabel(b acp.ContentBlock) (label, uri string, ok bool) {
	switch b.Type {
	case "resource_link":
		name := b.Name
		if name == "" && b.URI != "" {
			if p, _ := parseAIFileURI(b.URI); p != "" {
				name = filepath.Base(p)
			} else {
				name = b.URI
			}
		}
		if name == "" {
			return "", "", false
		}
		return name, b.URI, true
	case "resource":
		if b.Resource == nil || b.Resource.URI == "" {
			return "", "", false
		}
		p, line := parseAIFileURI(b.Resource.URI)
		name := filepath.Base(p)
		if name == "" || name == "." {
			name = b.Resource.URI
		}
		if line > 0 {
			name += ":" + strconv.Itoa(line)
		}
		return name, b.Resource.URI, true
	default:
		return "", "", false
	}
}

// aiAgentMessage renders a streamed or completed agent reply with MyGo markdown.
func (w *Workbench) aiAgentMessage(c *ui.Context, p *theme.Palette, chat *aiChatSession, idx int, entry *agents.Entry, streaming bool) {
	if strings.TrimSpace(entry.Text) == "" {
		return
	}
	opts := w.aiEntryMarkdownOpts(p, chat, idx, entry.Rev, entry.Text, streaming, false)
	ui.Column(c.Key("ai-agent-"+strconv.Itoa(idx))).MinWidth(0).AlignItems(ui.Stretch).
		Padding(0, theme.Space2).Children(func() {
		key := c.Key("ai-agent-md-" + strconv.Itoa(idx))
		if streaming {
			mygomd.Stream(key, entry.Text, opts)
		} else {
			mygomd.View(key, entry.Text, opts)
		}
	})
}

// aiThoughtEntry renders a collapsible thought block (collapsed by default).
func (w *Workbench) aiThoughtEntry(c *ui.Context, p *theme.Palette, chat *aiChatSession, idx int, entry *agents.Entry, streaming bool) {
	if strings.TrimSpace(entry.Text) == "" && !streaming {
		return
	}
	expanded := chat.expandedThoughts[idx]
	label := locales.AiThoughtDone()
	if streaming {
		label = locales.AiThoughtRunning()
	}

	ui.Column(c.Key("ai-thought-" + strconv.Itoa(idx))).MinWidth(0).AlignItems(ui.Stretch).Gap(theme.Space4).Children(func() {
		row := ui.ButtonBase(c.Key("toggle")).Height(theme.GitRowHeight).Padding(0, theme.Space6).
			Gap(theme.Space6).Radius(theme.RadiusS).Justify(ui.Start).Cursor(ui.CursorPointer).
			Label(label).Expanded(expanded)
		if row.Hovered() || row.Pressed() {
			row.Background(p.Hover)
		}
		row.Children(func() {
			if streaming {
				ui.Spinner(c).Size(theme.AISpinnerSize, theme.AISpinnerSize).TextColor(p.Text3).Label(label)
			} else {
				ui.Icon(c, icons.Brain).FontSize(theme.IconSmall).TextColor(p.Text3).Shrink(0)
			}
			ui.Text(c, label).FontSize(theme.FontSmall).TextColor(p.Text3).SingleLine().MinWidth(0).Shrink(1)
			chev := icons.ChevronRight
			if expanded {
				chev = icons.ChevronDown
			}
			ui.Icon(c, chev).FontSize(theme.PathIconSize).TextColor(p.Text3).Shrink(0)
		})
		row.OnClick(func() {
			if chat.expandedThoughts == nil {
				chat.expandedThoughts = make(map[int]bool)
			}
			chat.expandedThoughts[idx] = !expanded
		})

		if expanded && strings.TrimSpace(entry.Text) != "" {
			opts := w.aiEntryMarkdownOpts(p, chat, idx, entry.Rev, entry.Text, streaming, true)
			ui.Column(c).MinWidth(0).AlignItems(ui.Stretch).
				Margin(0, 0, 0, theme.Space8).Padding(theme.Space2, theme.Space4, theme.Space2, theme.Space10).
				BorderWidth(0, 0, 0, theme.Space2).BorderColor(p.Line).Children(func() {
				key := c.Key("ai-thought-md-" + strconv.Itoa(idx))
				if streaming {
					mygomd.Stream(key, entry.Text, opts)
				} else {
					mygomd.View(key, entry.Text, opts)
				}
			})
		}
	})
}

// aiToolCard renders an expandable tool call card and any attached permission request.
func (w *Workbench) aiToolCard(c *ui.Context, p *theme.Palette, chat *aiChatSession, idx int, tool *agents.ToolCall) {
	toolKey := tool.ID
	if toolKey == "" {
		toolKey = "idx-" + strconv.Itoa(idx)
	}
	title, content, locations := w.aiResolvedToolDetails(tool)
	hasBody := len(content) > 0 || len(locations) > 0
	expanded := chat.expandedTools[toolKey]

	statusIcon, tone, spinning := aiToolStatusVisual(tool.Status)
	statusColor := p.Text3
	switch tone {
	case aiToneRunning:
		statusColor = p.AccentText
	case aiToneSuccess:
		statusColor = p.Added
	case aiToneDanger:
		statusColor = p.Deleted
	}

	ui.Column(c.Key("ai-tool-" + toolKey)).MinWidth(0).AlignItems(ui.Stretch).Gap(theme.Space6).Children(func() {
		ui.Column(c).MinWidth(0).AlignItems(ui.Stretch).Radius(theme.RadiusM).
			Background(p.Elev).Border(theme.Hairline, p.Line).Children(func() {
			head := ui.ButtonBase(c.Key("head")).MinHeight(theme.ButtonHeight).
				Padding(theme.Space4, theme.Space8).Gap(theme.Space6).Radius(theme.RadiusM).
				Justify(ui.Start).Label(title).Description(aiToolStatusLabel(tool.Status))
			if hasBody {
				head.Cursor(ui.CursorPointer).Expanded(expanded)
				if head.Hovered() || head.Pressed() {
					head.Background(p.Hover)
				}
				head.OnClick(func() {
					if chat.expandedTools == nil {
						chat.expandedTools = make(map[string]bool)
					}
					chat.expandedTools[toolKey] = !expanded
				})
			} else {
				head.Cursor(ui.CursorDefault)
			}
			head.Children(func() {
				ui.Icon(c, aiToolKindIcon(tool.Kind)).FontSize(theme.IconSmall).TextColor(p.Text2).Shrink(0)
				titleColor := p.Text
				if tone == aiToneMuted {
					titleColor = p.Text2
				}
				ui.Text(c, title).FontSize(theme.FontSmall).FontWeight(theme.WeightMedium).
					TextColor(titleColor).SingleLine().MinWidth(0).Grow(1).Tooltip(title)
				if spinning {
					ui.Spinner(c).Size(theme.AISpinnerSize, theme.AISpinnerSize).TextColor(statusColor).
						Label(aiToolStatusLabel(tool.Status))
				} else if statusIcon != nil {
					ui.Icon(c, statusIcon).FontSize(theme.IconSmall).TextColor(statusColor).Shrink(0)
				}
				if hasBody {
					chev := icons.ChevronRight
					if expanded {
						chev = icons.ChevronDown
					}
					ui.Icon(c, chev).FontSize(theme.PathIconSize).TextColor(p.Text3).Shrink(0)
				}
			})

			if expanded && hasBody {
				ui.Column(c).MinWidth(0).AlignItems(ui.Stretch).
					Padding(theme.Space6, theme.Space8, theme.Space8, theme.Space8).Gap(theme.Space8).
					BorderWidth(theme.Hairline, 0, 0, 0).BorderColor(p.Line).Children(func() {
					if len(locations) > 0 {
						w.aiToolLocations(c, p, locations)
					}
					for ci, item := range content {
						w.aiToolContentItem(c.Key("content-"+strconv.Itoa(ci)), p, item)
					}
				})
			}
		})

		if tool.Permission != nil {
			w.aiPermissionCard(c, p, chat, tool, content)
		}
	})
}

// aiResolvedToolDetails returns the tool's display title (falling back to its
// kind), content and locations.
func (w *Workbench) aiResolvedToolDetails(tool *agents.ToolCall) (title string, content []acp.ToolCallContent, locations []acp.ToolCallLocation) {
	title = tool.Title
	if title == "" {
		title = aiToolKindFallbackTitle(tool.Kind)
	}
	return title, tool.Content, tool.Locations
}

func (w *Workbench) aiToolLocations(c *ui.Context, p *theme.Palette, locations []acp.ToolCallLocation) {
	ui.Row(c).Wrap().Gap(theme.Space4).Children(func() {
		for i, loc := range locations {
			path := loc.Path
			line := 0
			if loc.Line != nil && *loc.Line > 0 {
				line = *loc.Line
			}
			display := w.relPath(path)
			if line > 0 {
				display += ":" + strconv.Itoa(line)
			}
			btn := ui.ButtonBase(c.Key("loc-"+strconv.Itoa(i))).Height(theme.ChipHeight).
				Padding(0, theme.Space6).Gap(theme.Space4).Radius(theme.RadiusS).
				Background(p.Base).Border(theme.Hairline, p.Line).
				Cursor(ui.CursorPointer).Label(display).Tooltip(display)
			if btn.Hovered() || btn.Pressed() {
				btn.Background(p.Hover.Over(p.Base))
			}
			btn.Children(func() {
				ui.Icon(c, icons.OpenFile).FontSize(theme.PathIconSize).TextColor(p.Text3).Shrink(0)
				ui.Text(c, display).Font(theme.CodeFont).FontSize(theme.FontCaption).
					TextColor(p.AccentText).SingleLine().MinWidth(0).Shrink(1)
			})
			btn.OnClick(func() { w.aiOpenLocation(path, line) })
		}
	})
}

func (w *Workbench) aiToolContentItem(c *ui.Context, p *theme.Palette, item acp.ToolCallContent) {
	switch item.Type {
	case "content":
		if item.Content == nil {
			return
		}
		if item.Content.Type == "text" && strings.TrimSpace(item.Content.Text) != "" {
			opts := &mygomd.Options{
				Theme:  w.aiMarkdownTheme(p, false),
				OnLink: w.aiHandleMarkdownLink,
			}
			ui.Scroll(c.Key("text-scroll")).MaxHeight(theme.AIToolOutputMaxHeight).
				Padding(0, theme.ScrollbarGutter, 0, 0).Children(func() {
				ui.Column(c).WidthPercent(100).AlignItems(ui.Stretch).Children(func() {
					mygomd.View(c.Key("md"), item.Content.Text, opts)
				})
			})
		} else if label, uri, ok := aiBlockRefLabel(*item.Content); ok {
			btn := ui.ButtonBase(c.Key("ref")).Height(theme.ChipHeight).Padding(0, theme.Space6).
				Gap(theme.Space4).Radius(theme.RadiusS).Background(p.Base).Border(theme.Hairline, p.Line).
				Cursor(ui.CursorPointer).Label(label)
			if btn.Hovered() || btn.Pressed() {
				btn.Background(p.Hover.Over(p.Base))
			}
			btn.Children(func() {
				ui.Icon(c, icons.OpenFile).FontSize(theme.PathIconSize).TextColor(p.Text3).Shrink(0)
				ui.Text(c, label).FontSize(theme.FontCaption).TextColor(p.Text2).SingleLine()
			})
			if uri != "" {
				btn.OnClick(func() { w.aiHandleMarkdownLink(uri) })
			}
		}
	case "diff":
		w.aiToolDiffPreview(c, p, item)
	case "terminal":
		if item.TerminalID != "" {
			ui.Row(c).Gap(theme.Space6).Padding(theme.Space4, theme.Space6).Radius(theme.RadiusS).
				Background(p.Base).Border(theme.Hairline, p.Line).Children(func() {
				ui.Icon(c, icons.Session).FontSize(theme.IconSmall).TextColor(p.Text3).Shrink(0)
				ui.Text(c, locales.AiToolTerminalRef(item.TerminalID)).Font(theme.CodeFont).
					FontSize(theme.FontCaption).TextColor(p.Text2).SingleLine().MinWidth(0).Shrink(1)
			})
		}
	}
}

const aiDiffContextLines = 2

func (w *Workbench) aiToolDiffPreview(c *ui.Context, p *theme.Palette, item acp.ToolCallContent) {
	oldText := ""
	if item.OldText != nil {
		oldText = *item.OldText
	}
	newText := item.NewText
	diffPath := item.Path
	absPath := diffPath
	if absPath != "" && !filepath.IsAbs(absPath) && w.ws != nil {
		absPath = filepath.Join(w.ws.Root(), filepath.FromSlash(absPath))
	}
	displayPath := w.relPath(absPath)
	if displayPath == "" {
		displayPath = diffPath
	}

	ui.Column(c.Key("diff")).MinWidth(0).AlignItems(ui.Stretch).Radius(theme.RadiusS).
		Background(p.Base).Border(theme.Hairline, p.Line).Clip().Children(func() {
		ui.Row(c).Height(theme.GitRowHeight).Padding(0, theme.Space4, 0, theme.Space8).Gap(theme.Space6).
			Background(p.Chrome).BorderWidth(0, 0, theme.Hairline, 0).BorderColor(p.Line).Children(func() {
			ui.Icon(c, icons.Diff).FontSize(theme.PathIconSize).TextColor(p.Text3).Shrink(0)
			ui.Text(c, displayPath).Font(theme.CodeFont).FontSize(theme.FontCaption).
				TextColor(p.Text2).SingleLine().MinWidth(0).Grow(1).Tooltip(displayPath)
			IconButton{
				Icon:     icons.Diff,
				Label:    locales.AiViewDiffInEditor(),
				Size:     Compact,
				Disabled: absPath == "",
			}.Build(c.Key("open-diff")).OnClick(func() {
				w.openInlineDiff(absPath, oldText, newText)
			})
		})

		lines := buildCompactUnifiedDiff(oldText, newText, aiDiffContextLines)
		if len(lines) == 0 {
			return
		}
		ui.Scroll(c.Key("diff-scroll")).MaxHeight(theme.AIDiffMaxHeight).
			Padding(theme.Space4, 0).Children(func() {
			ui.Column(c).WidthPercent(100).AlignItems(ui.Stretch).Selectable().Children(func() {
				for i, l := range lines {
					row := ui.Row(c.Key("dl-"+strconv.Itoa(i))).Padding(0, theme.ScrollbarGutter, 0, theme.Space8).MinWidth(0)
					prefix := " "
					fg := p.Text2
					switch l.Kind {
					case '-':
						row.Background(p.DiffDeletedTint())
						prefix, fg = "-", p.Deleted
					case '+':
						row.Background(p.DiffAddedTint())
						prefix, fg = "+", p.Added
					case '@':
						row.Background(p.Chrome)
						prefix, fg = "", p.Text3
					}
					row.Children(func() {
						ui.Text(c, prefix+l.Text).Font(theme.CodeFont).FontSize(theme.FontCaption).
							LineHeight(theme.AIDiffLineHeight).TextColor(fg).MinWidth(0)
					})
				}
			})
		})
	})
}

// aiPermissionCard renders the highlighted permission prompt underneath its tool call.
func (w *Workbench) aiPermissionCard(c *ui.Context, p *theme.Palette, chat *aiChatSession, tool *agents.ToolCall, content []acp.ToolCallContent) {
	perm := tool.Permission
	if perm == nil {
		return
	}
	responding := chat.permResponding[perm.ID]
	defaultFocusIdx := aiPermissionDefaultFocusIndex(perm.Options)

	ui.Column(c.Key("ai-perm-"+string(perm.ID))).MinWidth(0).AlignItems(ui.Stretch).
		Padding(theme.Space8, theme.Space10).Gap(theme.Space8).
		Radius(theme.RadiusM).Background(p.AIPermissionBg()).Border(theme.Hairline, p.Accent).
		Role(ui.RoleAlert).Label(locales.AiPermissionTitle()).Children(func() {
		ui.Row(c).Gap(theme.Space6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.ShieldAlert).FontSize(theme.IconSize).TextColor(p.AccentText).Shrink(0)
			ui.Text(c, locales.AiPermissionTitle()).FontSize(theme.FontUI).FontWeight(theme.WeightSemibold).
				TextColor(p.Text).SingleLine().MinWidth(0).Shrink(1)
		})
		ui.Text(c, locales.AiPermissionHint()).FontSize(theme.FontSmall).TextColor(p.Text2)

		// Show compact diff preview inline when the tool isn't expanded yet.
		toolKey := tool.ID
		if !chat.expandedTools[toolKey] {
			for ci, item := range content {
				if item.Type == "diff" {
					w.aiToolDiffPreview(c.Key("perm-diff-"+strconv.Itoa(ci)), p, item)
				}
			}
		}

		ui.Row(c).Wrap().Gap(theme.Space6).Children(func() {
			for i, opt := range perm.Options {
				o := opt
				label := o.Name
				if label == "" {
					label = o.OptionID
				}
				var btn ui.Element
				if aiPermissionOptionIsSecondary(o.Kind) {
					btn = aiSecondaryTextButton(c.Key("opt-"+strconv.Itoa(i)), p, label)
				} else {
					btn = textButton(c.Key("opt-"+strconv.Itoa(i)), p, label, buttonNormal)
				}
				if i == defaultFocusIdx {
					if chat.permHandles == nil {
						chat.permHandles = make(map[agents.PermissionID]*ui.Handle)
					}
					h := chat.permHandles[perm.ID]
					if h == nil {
						h = &ui.Handle{}
						chat.permHandles[perm.ID] = h
					}
					btn.Bind(h)
					if !chat.permFocused[perm.ID] {
						if chat.permFocused == nil {
							chat.permFocused = make(map[agents.PermissionID]bool)
						}
						chat.permFocused[perm.ID] = true
						h.Focus(c)
					}
				}
				setButtonDisabled(btn, responding).OnClick(func() {
					w.aiRespondPermission(perm.ID, o.OptionID)
				})
			}
		})
	})
}

// aiSecondaryTextButton is a subtle secondary text button used for reject
// options in permission confirmation cards.
func aiSecondaryTextButton(c *ui.Context, p *theme.Palette, label string) ui.Element {
	b := ui.ButtonBase(c).Height(theme.ButtonHeight).Padding(0, theme.Space12).Radius(theme.RadiusM).
		Border(theme.Hairline, p.Line).Background(p.Base).Label(label).Cursor(ui.CursorPointer)
	if b.Hovered() || b.Pressed() {
		b.Background(p.Hover.Over(p.Base))
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(theme.FontUI).FontWeight(theme.WeightMedium).TextColor(p.Text2).SingleLine()
	})
	return b
}
