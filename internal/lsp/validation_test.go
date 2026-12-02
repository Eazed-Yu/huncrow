package lsp

import (
	"encoding/json"
	"testing"

	"github.com/Licoy/huncrow/internal/settings"
)

func TestValidateServer(t *testing.T) {
	custom := settings.LSPServer{Command: []string{"lua-ls"}, FileTypes: []string{".lua"}}
	user := map[string]settings.LSPServer{"lua": custom, "occupied": {}}
	cases := []struct {
		name, oldName string
		entry         settings.LSPServer
		want          ValidationCode
	}{
		{"new", "", custom, ValidOK},
		{"lua", "lua", custom, ValidOK},
		{"renamed", "lua", custom, ValidOK},
		{"gopls", "gopls", settings.LSPServer{}, ValidOK},
		{"go", "go", settings.LSPServer{}, ValidOK},
		{"cpp-ls", "", settings.LSPServer{Command: []string{"cpp-ls"}, Languages: []string{"unknown", "cpp"}}, ValidOK},
		{" \t", "", custom, InvalidName},
		{"occupied", "lua", custom, NameTaken},
		{"gopls", "", custom, NameTaken},
		{"go", "lua", custom, NameTaken},
		{"new", "", settings.LSPServer{}, CommandRequired},
		{"go", "go", settings.LSPServer{Command: []string{"gopls", ""}}, CommandRequired},
		{"new", "", settings.LSPServer{Command: []string{"server"}, Languages: []string{"gopls"}}, FileTypesRequired},
		{"go", "go", settings.LSPServer{FileTypes: []string{".d.ts"}}, InvalidFileType},
		{"go", "go", settings.LSPServer{Env: map[string]string{"bad=key": "value"}}, InvalidEnv},
		{"go", "go", settings.LSPServer{Settings: json.RawMessage(`true`)}, InvalidSettingsJSON},
		{"go", "go", settings.LSPServer{InitializationOptions: json.RawMessage(`{"broken":`)}, InvalidInitOptionsJSON},
	}
	for _, tc := range cases {
		if got := ValidateServer(tc.name, tc.oldName, tc.entry, user); got != tc.want {
			t.Errorf("ValidateServer(%q, %q, %+v) = %v, want %v", tc.name, tc.oldName, tc.entry, got, tc.want)
		}
	}
}
