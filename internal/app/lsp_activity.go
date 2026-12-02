package app

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/Licoy/huncrow/internal/lsp"
	"github.com/Licoy/huncrow/locales"
)

const maxLSPNoticeRunes = 100

// containsPercent reports whether s already contains a percentage token like "24%".
func containsPercent(s string) bool {
	for i := 1; i < len(s); i++ {
		if s[i] == '%' && s[i-1] >= '0' && s[i-1] <= '9' {
			return true
		}
	}
	return false
}

// singleLineText collapses runs of whitespace and line breaks into single spaces.
func singleLineText(s string) string {
	fields := strings.FieldsFunc(strings.TrimSpace(s), unicode.IsSpace)
	return strings.Join(fields, " ")
}

// truncateRunes caps s at maxRunes, appending an ellipsis when truncated.
func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == maxRunes {
			return s[:i] + "…"
		}
		count++
	}
	return s
}

// formatLSPProgressItem formats a single in-flight progress item for the status
// bar, tooltip, and status menu. When Message starts with Title, only Message is
// shown; when the text already contains a percentage, Percentage is not appended.
func formatLSPProgressItem(p lsp.Progress) string {
	title := singleLineText(p.Title)
	msg := singleLineText(p.Message)
	var body string
	switch {
	case msg != "" && (title == "" || strings.HasPrefix(msg, title)):
		body = msg
	case msg != "":
		body = locales.StatusLSPProgressDetail(title, msg)
	default:
		body = title
	}
	if p.Percentage >= 0 && p.Percentage <= 100 && !containsPercent(body) {
		pct := strconv.Itoa(p.Percentage) + "%"
		if body == "" {
			body = pct
		} else {
			body += " " + pct
		}
	}
	return body
}

// formatLSPStatusProgress formats the status bar label for a ready language
// server with active progress, taking the latest (last) item.
func formatLSPStatusProgress(serverName string, items []lsp.Progress) string {
	if len(items) == 0 {
		return ""
	}
	detail := formatLSPProgressItem(items[len(items)-1])
	if detail == "" {
		return serverName
	}
	return locales.StatusLSPProgress(serverName, detail)
}

// formatLSPTooltip builds the multi-line tooltip for the status bar LSP item,
// listing every active progress item and any uncleared server warning.
func formatLSPTooltip(serverName string, items []lsp.Progress, warning string) string {
	lines := make([]string, 0, 1+len(items)+1)
	lines = append(lines, locales.StatusLSPTooltip(serverName))
	for _, item := range items {
		if line := formatLSPProgressItem(item); line != "" {
			lines = append(lines, line)
		}
	}
	if warning != "" {
		lines = append(lines, locales.StatusLSPWarningTooltip(warning))
	}
	return strings.Join(lines, "\n")
}

// normalizeLSPServerMessage replaces terse jdtls ProjectStatus tokens
// ("WARNING" / "ERROR") with a localized, user-facing explanation.
func normalizeLSPServerMessage(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "WARNING" || trimmed == "ERROR" {
		return locales.LspProjectConfigWarning()
	}
	return trimmed
}

// lspMessageEffect describes the UI side effects of a single lsp.ServerMessage.
type lspMessageEffect struct {
	logText     string
	logErr      bool
	toastText   string
	warningText string
	setWarning  bool
}

// processLSPServerMessage maps a server message onto output logging, toast
// notifications, and status-bar warning state according to its severity.
func processLSPServerMessage(msg lsp.ServerMessage) lspMessageEffect {
	text := normalizeLSPServerMessage(msg.Message)
	if text == "" {
		return lspMessageEffect{}
	}
	full := locales.LspServerMessage(msg.Server, text)
	switch msg.Type {
	case lsp.MessageError:
		notice := locales.LspServerMessage(msg.Server, truncateRunes(singleLineText(text), maxLSPNoticeRunes))
		return lspMessageEffect{
			logText:   full,
			logErr:    true,
			toastText: notice,
		}
	case lsp.MessageWarning:
		return lspMessageEffect{
			logText:     full,
			logErr:      false,
			warningText: singleLineText(text),
			setWarning:  true,
		}
	default:
		return lspMessageEffect{}
	}
}

func (w *Workbench) onLSPMessage(msg lsp.ServerMessage) {
	eff := processLSPServerMessage(msg)
	if eff.logText != "" {
		w.logf(outputLSP, eff.logErr, eff.logText)
	}
	if eff.toastText != "" {
		w.toastAction(eff.toastText, locales.LspServerViewOutput(), w.openLSPOutput)
	}
	if eff.setWarning && msg.Server != "" {
		if w.lsp.warnings == nil {
			w.lsp.warnings = make(map[string]string)
		}
		w.lsp.warnings[msg.Server] = eff.warningText
	}
}

func (w *Workbench) lspWarningFor(name string) string {
	if name == "" || w.lsp.warnings == nil {
		return ""
	}
	return w.lsp.warnings[name]
}

func (w *Workbench) clearLSPWarning(name string) {
	if name != "" && w.lsp.warnings != nil {
		delete(w.lsp.warnings, name)
	}
}

func (w *Workbench) clearAllLSPWarnings() {
	clear(w.lsp.warnings)
}
