package app

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/Licoy/huncrow/internal/lsp"
	"github.com/Licoy/huncrow/internal/settings"
	"github.com/Licoy/huncrow/internal/shellenv"
	"github.com/Licoy/huncrow/locales"
)

type lspServerDraft struct {
	name, command, env, initOptions, settings string
	languages, fileTypes, rootMarkers         lspTokenDraft
	enabled, advanced                         bool
	legacyEnv                                 map[string]string
}

type lspTokenDraft struct {
	tokens []string
	query  string
}

func newLSPTokenDraft(values []string) lspTokenDraft {
	var d lspTokenDraft
	// TokenField uses the token text as its chip key.
	for _, value := range values {
		if !slices.Contains(d.tokens, value) {
			d.tokens = append(d.tokens, value)
		}
	}
	return d
}

func (d lspTokenDraft) values() []string {
	query := strings.TrimSpace(d.query)
	if query == "" || slices.Contains(d.tokens, query) {
		return d.tokens
	}
	return append(slices.Clip(d.tokens), query)
}

func lspServerDefaults(name string) lsp.ServerSpec {
	for _, defaults := range lsp.Builtin() {
		if defaults.Name == name {
			return defaults
		}
	}
	return lsp.ServerSpec{}
}

func lspUserServer(user map[string]settings.LSPServer, defaults lsp.ServerSpec, name string) settings.LSPServer {
	if entry, ok := user[name]; ok {
		return entry
	}
	for _, lang := range defaults.Languages {
		if entry, ok := user[lang]; ok {
			return entry
		}
	}
	return settings.LSPServer{}
}

func newLSPServerDraft(name string, entry settings.LSPServer) *lspServerDraft {
	entry = entry.Clone()
	env := strings.Join(lspEnvEntries(entry.Env), "\n")
	d := &lspServerDraft{
		name: name, command: shellenv.JoinCommandLine(entry.Command), env: env,
		initOptions: string(entry.InitializationOptions), settings: string(entry.Settings),
		languages: newLSPTokenDraft(entry.Languages), fileTypes: newLSPTokenDraft(entry.FileTypes),
		rootMarkers: newLSPTokenDraft(entry.RootMarkers), enabled: !entry.Disabled,
		advanced: len(entry.RootMarkers) != 0 || env != "" || len(entry.InitializationOptions) != 0 || len(entry.Settings) != 0,
	}
	// Existing JSON can contain values that cannot be represented as one entry per line.
	if parsed, ok := parseLSPEnv(env); !ok || !maps.Equal(parsed, entry.Env) {
		d.legacyEnv = entry.Env
	}
	return d
}

func (d *lspServerDraft) environment() (map[string]string, bool) {
	if d.legacyEnv != nil {
		return d.legacyEnv, true
	}
	return parseLSPEnv(d.env)
}

func (d *lspServerDraft) validate(oldName string, user map[string]settings.LSPServer) (string, settings.LSPServer, string) {
	name := d.name
	if name != oldName {
		name = strings.TrimSpace(name)
	}
	command, err := shellenv.SplitCommandLine(d.command)
	if err != nil {
		return name, settings.LSPServer{}, locales.LspInvalidCommandLine()
	}
	env, ok := d.environment()
	if !ok {
		return name, settings.LSPServer{}, locales.LspInvalidEnv()
	}
	entry := settings.LSPServer{
		Command: command, Languages: d.languages.values(), FileTypes: d.fileTypes.values(),
		RootMarkers: d.rootMarkers.values(), Env: env, Disabled: !d.enabled,
	}
	if raw := strings.TrimSpace(d.initOptions); raw != "" {
		entry.InitializationOptions = json.RawMessage(raw)
	}
	if raw := strings.TrimSpace(d.settings); raw != "" {
		entry.Settings = json.RawMessage(raw)
	}
	return name, entry, lspValidationMessage(lsp.ValidateServer(name, oldName, entry, user))
}

func parseLSPEnv(text string) (map[string]string, bool) {
	var env map[string]string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !found || key == "" || strings.ContainsRune(line, '\x00') {
			return nil, false
		}
		if env == nil {
			env = make(map[string]string)
		}
		env[key] = value
	}
	return env, true
}

func lspEnvEntries(env map[string]string) []string {
	var lines []string
	for _, key := range slices.Sorted(maps.Keys(env)) {
		lines = append(lines, key+"="+env[key])
	}
	return lines
}

// lspServerSettings stores the effective override under the name used by the
// registry, retiring every legacy key for that built-in server.
func lspServerSettings(user map[string]settings.LSPServer, defaults lsp.ServerSpec, oldName, name string, value *settings.LSPServer) map[string]settings.LSPServer {
	next := maps.Clone(user)
	if oldName != name || value == nil {
		delete(next, oldName)
	}
	if defaults.Builtin {
		delete(next, name)
		for _, alias := range defaults.Languages {
			delete(next, alias)
		}
	}
	if value != nil {
		entry := lspServerDifference(defaults, name, *value)
		if !defaults.Builtin || !lspEmptyEntry(entry) {
			if next == nil {
				next = make(map[string]settings.LSPServer)
			}
			next[name] = entry.Clone()
		}
	}
	return next
}

func lspServerDifference(defaults lsp.ServerSpec, name string, entry settings.LSPServer) settings.LSPServer {
	if defaults.Builtin {
		if slices.Equal(entry.Command, defaults.Command) {
			entry.Command = nil
		}
		if slices.Equal(entry.Languages, defaults.Languages) {
			entry.Languages = nil
		}
		if slices.Equal(entry.RootMarkers, defaults.RootMarkers) {
			entry.RootMarkers = nil
		}
	} else if len(entry.Languages) == 1 && entry.Languages[0] == name {
		entry.Languages = nil
	}
	return entry
}

func lspEmptyEntry(s settings.LSPServer) bool {
	return !s.Disabled && len(s.Command)+len(s.Languages)+len(s.FileTypes)+len(s.RootMarkers)+
		len(s.Env)+len(s.InitializationOptions)+len(s.Settings) == 0
}

func lspValidationMessage(code lsp.ValidationCode) string {
	switch code {
	case lsp.ValidOK:
		return ""
	case lsp.InvalidName:
		return locales.LspInvalidName()
	case lsp.NameTaken:
		return locales.LspNameTaken()
	case lsp.CommandRequired:
		return locales.LspCommandRequired()
	case lsp.FileTypesRequired:
		return locales.LspFileTypesRequired()
	case lsp.InvalidFileType:
		return locales.LspInvalidFileType()
	case lsp.InvalidEnv:
		return locales.LspInvalidEnv()
	case lsp.InvalidSettingsJSON:
		return locales.LspInvalidSettingsJson()
	case lsp.InvalidInitOptionsJSON:
		return locales.LspInvalidInitJson()
	default:
		return locales.LspInvalidServer()
	}
}
