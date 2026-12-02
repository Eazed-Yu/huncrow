package app

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Licoy/huncrow/internal/lsp"
	"github.com/Licoy/huncrow/internal/settings"
	"github.com/Licoy/huncrow/locales"
)

func TestLSPServerDraftRoundTrip(t *testing.T) {
	for _, disabled := range []bool{true, false} {
		entry := settings.LSPServer{
			Command: []string{"/some dir/lua-ls", "--stdio", "a'b"}, Languages: []string{"lua"},
			FileTypes: []string{".lua", "LuaFile"}, RootMarkers: []string{"lua.json"},
			InitializationOptions: json.RawMessage(`[{"enable":true}]`), Settings: json.RawMessage(`{"lua": {"x":null}}`),
			Env: map[string]string{"KEY": "a=b  ", "EMPTY": ""}, Disabled: disabled,
		}
		draft := newLSPServerDraft("lua", entry)
		if !draft.advanced || draft.enabled == disabled {
			t.Errorf("advanced = %v, enabled = %v for disabled = %v", draft.advanced, draft.enabled, disabled)
		}
		name, got, message := draft.validate("lua", nil)
		if message != "" || name != "lua" || !reflect.DeepEqual(got, entry) {
			t.Errorf("draft round trip = (%q, %+v, %q), want lua, %+v and no error", name, got, message, entry)
		}
	}
	legacy := settings.LSPServer{
		Languages:   []string{"lua", "luau", "lua"},
		FileTypes:   []string{"LuaFile", ".lua", "LuaFile"},
		RootMarkers: []string{"lua.json", ".luarc.json", "lua.json"},
	}
	draft := newLSPServerDraft("lua", legacy)
	if !slices.Equal(draft.languages.tokens, []string{"lua", "luau"}) ||
		!slices.Equal(draft.fileTypes.tokens, []string{"LuaFile", ".lua"}) ||
		!slices.Equal(draft.rootMarkers.tokens, []string{"lua.json", ".luarc.json"}) {
		t.Errorf("legacy labels should keep only the first occurrence in order: %+v", draft)
	}
}

func TestLSPServerSettingsOverrides(t *testing.T) {
	defaults := lspServerDefaults("typescript-language-server")
	override := settings.LSPServer{
		Command: defaults.Command, Languages: defaults.Languages, FileTypes: []string{".js"},
		RootMarkers: defaults.RootMarkers, Disabled: true,
	}
	user := map[string]settings.LSPServer{"typescript": override, "javascript": {}, "other": {}}
	draft := newLSPServerDraft(defaults.Name, lspUserServer(user, defaults, defaults.Name))
	name, entry, message := draft.validate(defaults.Name, user)
	if message != "" {
		t.Fatal(message)
	}
	got := lspServerSettings(user, defaults, defaults.Name, name, &entry)
	want := map[string]settings.LSPServer{name: {FileTypes: []string{".js"}, Disabled: true}, "other": {}}
	if !reflect.DeepEqual(got, want) || len(user) != 3 {
		t.Errorf("migrated settings = %+v, original = %+v, want %+v and unchanged aliases", got, user, want)
	}
	draft.enabled = true
	draft.fileTypes.tokens = nil
	draft.settings = " \n\t"
	draft.initOptions = "\t"
	_, entry, message = draft.validate(name, user)
	if message != "" || entry.Settings != nil || entry.InitializationOptions != nil {
		t.Fatalf("blank JSON validation = %+v, %q", entry, message)
	}
	if got := lspServerSettings(user, defaults, name, name, &entry); !reflect.DeepEqual(got, map[string]settings.LSPServer{"other": {}}) {
		t.Errorf("default settings entry was retained: %+v", got)
	}
	if got := lspServerSettings(user, defaults, name, name, nil); !reflect.DeepEqual(got, map[string]settings.LSPServer{"other": {}}) {
		t.Errorf("reset settings retained aliases: %+v", got)
	}
}

func TestLSPServerSettingsRenamesCustom(t *testing.T) {
	user := map[string]settings.LSPServer{"old": {Command: []string{"server"}}, "other": {}}
	draft := newLSPServerDraft("old", lspUserServer(user, lsp.ServerSpec{}, "old"))
	draft.name = "  renamed  "
	draft.fileTypes.query = " .lua "
	name, entry, message := draft.validate("old", user)
	if message != "" {
		t.Fatal(message)
	}
	want := map[string]settings.LSPServer{"renamed": {Command: []string{"server"}, FileTypes: []string{".lua"}}, "other": {}}
	if got := lspServerSettings(user, lsp.ServerSpec{}, "old", name, &entry); !reflect.DeepEqual(got, want) || len(user) != 2 {
		t.Errorf("renamed settings = %+v, original = %+v, want %+v and unchanged original name", got, user, want)
	}
}

func TestLSPFormEnvironment(t *testing.T) {
	for _, tc := range []struct {
		text string
		want map[string]string
		ok   bool
	}{
		{" \n\t\r\n", nil, true},
		{"\n A = a=b = c  \r\nEMPTY=\n\n", map[string]string{"A": " a=b = c  ", "EMPTY": ""}, true},
		{"A=ready\nmissing equals", nil, false},
		{"  =blank key", nil, false},
		{"A=invalid\x00", nil, false},
	} {
		got, ok := parseLSPEnv(tc.text)
		if ok != tc.ok || !maps.Equal(got, tc.want) {
			t.Errorf("parseLSPEnv(%q) = %v, %t, want %v, %t", tc.text, got, ok, tc.want, tc.ok)
		}
	}
	old := settings.LSPServer{Env: map[string]string{"SCRIPT": "one\nNEXT=two", " preserved ": "value"}}
	draft := newLSPServerDraft("gopls", old)
	_, entry, message := draft.validate("gopls", nil)
	if message != "" || !maps.Equal(entry.Env, old.Env) {
		t.Errorf("legacy environment = %v, %q, want original %v", entry.Env, message, old.Env)
	}
}

func TestLSPValidationMessages(t *testing.T) {
	if got := lspValidationMessage(lsp.ValidOK); got != "" {
		t.Errorf("success validation returned %q", got)
	}
	seen := map[string]bool{locales.LspInvalidServer(): true}
	for code := lsp.InvalidName; code <= lsp.InvalidInitOptionsJSON; code++ {
		message := lspValidationMessage(code)
		if message == "" || seen[message] {
			t.Errorf("validation code %v returned a missing or duplicate message %q", code, message)
		}
		seen[message] = true
	}
}

func TestLSPCommandCheckGeneration(t *testing.T) {
	d := &formDialog{open: true, generation: 2}
	input := lspCommandCheckInput{command: "server", env: "A=1", lspGen: 10}
	if !lspCommandCheckCurrent(d, d, 2, input, input) {
		t.Fatal("current command lookup was discarded")
	}
	for _, changed := range []lspCommandCheckInput{
		{command: "other", env: "A=1", lspGen: 10},
		{command: "server", env: "A=2", lspGen: 10},
		{command: "server", env: "A=1", lspGen: 11},
	} {
		if lspCommandCheckCurrent(d, d, 2, changed, input) {
			t.Errorf("stale result was accepted after input changed to %+v", changed)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	check := lspCommandCheck{input: input, cancel: cancel, message: "pending"}
	check.clear(d)
	if ctx.Err() == nil || check.message != "" || lspCommandCheckCurrent(d, d, 2, input, input) {
		t.Fatal("a superseded lookup was retained")
	}
	if lspCommandCheckCurrent(&formDialog{open: true}, d, 3, input, input) {
		t.Fatal("result was accepted for a replaced form")
	}
	d.open = false
	if lspCommandCheckCurrent(d, d, 3, input, input) {
		t.Fatal("result was accepted for a dismissed form")
	}
}

func TestLSPServerSettingsSearch(t *testing.T) {
	w := Workbench{set: settings.Settings{LSPServers: map[string]settings.LSPServer{
		"custom": {Languages: []string{"scriptlang"}, FileTypes: []string{"ScriptFile", ".script"}},
	}}}
	for _, query := range []string{"clangd", "typescriptreact", ".rs", "custom", "scriptlang", "scriptfile", ".script", "missing query"} {
		got := w.settingMatches("lsp.servers", func(texts ...string) bool {
			for _, s := range texts {
				if strings.Contains(strings.ToLower(s), query) {
					return true
				}
			}
			return false
		})
		if want := query != "missing query"; got != want {
			t.Errorf("lsp.servers search for %q = %t, want %t", query, got, want)
		}
	}
}
