package settings

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestLSPServersJSONRoundTrip(t *testing.T) {
	const source = `{
		"lsp.servers": {
			"go": ["gopls", "serve"],
			"lua": {
				"command": ["lua-ls"],
				"languages": ["lua"],
				"fileTypes": [".LUA", "Dockerfile"],
				"rootMarkers": [".luarc.json"],
				"initializationOptions": [null,{"nested":null}],
				"settings": {"nested":{"value":null}},
				"env": {"NO_COLOR": "", "PATH": "/opt/bin"},
				"disabled": true
			},
			"rust": {"command": ["rust-analyzer"]},
			"empty-array": [],
			"empty-object": {}
		}
	}`
	set, warnings, err := Load(writeSettings(t, source))
	want := map[string]LSPServer{
		"go": {Command: []string{"gopls", "serve"}},
		"lua": {
			Command:               []string{"lua-ls"},
			Languages:             []string{"lua"},
			FileTypes:             []string{".LUA", "Dockerfile"},
			RootMarkers:           []string{".luarc.json"},
			InitializationOptions: json.RawMessage(`[null,{"nested":null}]`),
			Settings:              json.RawMessage(`{"nested":{"value":null}}`),
			Env:                   map[string]string{"NO_COLOR": "", "PATH": "/opt/bin"},
			Disabled:              true,
		},
		"rust":         {Command: []string{"rust-analyzer"}},
		"empty-array":  {Command: []string{}},
		"empty-object": {},
	}
	if err != nil || len(warnings) != 0 || !reflect.DeepEqual(set.LSPServers, want) {
		t.Fatalf("Load = %+v, warnings = %v, error = %v, want %+v", set.LSPServers, warnings, err, want)
	}
	const encoded = `{"empty-array":[],"empty-object":{},"go":["gopls","serve"],"lua":{"command":["lua-ls"],"languages":["lua"],"fileTypes":[".LUA","Dockerfile"],"rootMarkers":[".luarc.json"],"initializationOptions":[null,{"nested":null}],"settings":{"nested":{"value":null}},"env":{"NO_COLOR":"","PATH":"/opt/bin"},"disabled":true},"rust":["rust-analyzer"]}`
	got, err := json.Marshal(set.LSPServers)
	if err != nil || string(got) != encoded {
		t.Fatalf("Marshal = %s, error = %v, want %s", got, err, encoded)
	}
	var roundTrip map[string]LSPServer
	if err := json.Unmarshal(got, &roundTrip); err != nil || !reflect.DeepEqual(roundTrip, want) {
		t.Fatalf("Unmarshal = %+v, error = %v, want %+v", roundTrip, err, want)
	}

	clone := set.LSPServers["lua"].Clone()
	clone.Command[0] = "other"
	clone.Languages[0] = "other"
	clone.FileTypes[0] = ".other"
	clone.RootMarkers[0] = ".other"
	clone.InitializationOptions[0] = '?'
	clone.Settings[0] = '?'
	clone.Env["PATH"] = "/other"
	if !reflect.DeepEqual(set.LSPServers, want) {
		t.Fatal("mutating the clone changed the configuration")
	}
}

func TestLoadInvalidLSPServers(t *testing.T) {
	for _, test := range []struct{ value, message string }{
		{`null`, "null is not supported"},
		{`{"custom":null}`, "null is not supported"},
		{`{"custom":["ls",null]}`, "command: null is not supported"},
		{`{"custom":{"command":null,"command":["ls"]}}`, "command: null is not supported"},
		{`{"custom":{"languages":[null]}}`, "languages: null is not supported"},
		{`{"custom":{"fileTypes":null}}`, "fileTypes: null is not supported"},
		{`{"custom":{"rootMarkers":null}}`, "rootMarkers: null is not supported"},
		{`{"custom":{"initializationOptions":null}}`, "initializationOptions: null is not supported"},
		{`{"custom":{"settings":null}}`, "settings: null is not supported"},
		{`{"custom":{"env":null}}`, "env: null is not supported"},
		{`{"custom":{"env":{"VAR":null}}}`, "env: null is not supported"},
		{`{"custom":{"disabled":null}}`, "disabled: null is not supported"},
		{`{"custom":{"comand":["ls"]}}`, `unknown field "comand"`},
		{`{"custom":true}`, "expected a language server object or command array"},
		{`{"  ":["ls"]}`, "expected a non-blank language server name"},
		{`{"custom":{"command":["ls",""]}}`, "expected non-empty command arguments"},
		{`{"custom":{"fileTypes":[""]}}`, "expected a filename or single extension"},
		{`{"custom":{"fileTypes":[".d.ts"]}}`, "expected a filename or single extension"},
		{`{"custom":{"fileTypes":["folder/Dockerfile"]}}`, "expected a filename or single extension"},
		{`{"custom":{"fileTypes":["folder\\Dockerfile"]}}`, "expected a filename or single extension"},
		{`{"custom":{"env":{"":"value"}}}`, "variable names"},
		{`{"custom":{"env":{"BAD=NAME":"value"}}}`, "variable names"},
		{`{"custom":{"env":{"BAD\u0000NAME":"value"}}}`, "variable names"},
		{`{"custom":{"env":{"VAR":"bad\u0000value"}}}`, "variable values"},
		{`{"custom":{"settings":[null]}}`, "expected a JSON object"},
	} {
		t.Run(test.value, func(t *testing.T) {
			const prior = "{\n  \"lsp.servers\": {\"go\": [\"gopls\"]},\n  \"lsp.servers\": "
			got, warnings, err := Load(writeSettings(t, prior+test.value+"\n}\n"))
			if err != nil || !reflect.DeepEqual(got, Defaults()) {
				t.Fatalf("Load = %+v, error = %v, want defaults", got, err)
			}
			if len(warnings) != 1 || warnings[0].Key != lspServersKey || warnings[0].Line != 3 || !strings.Contains(warnings[0].Msg, test.message) {
				t.Fatalf("warnings = %v, want lsp.servers on line 3 with %q", warnings, test.message)
			}
		})
	}
}

func TestSaveLSPServerPreservesJSONC(t *testing.T) {
	const source = `// Workbench settings
{
  "lsp.servers": {
    "lua" : {
      "command": ["lua-ls"],
      "settings": {"z": 9007199254740993, "a": null,}, // keep setting note
    },
    "go" : ["gopls"], // keep server note
  },
  "editor.lineNumbers": true, // keep explicit default
  "future.option": [ "preserved", ],
}
`
	path := writeSettings(t, source)
	set, warnings, err := Load(path)
	if err != nil || len(warnings) != 1 || warnings[0].Key != "future.option" {
		t.Fatalf("Load warnings = %v, error = %v", warnings, err)
	}
	lua := set.LSPServers["lua"]
	lua.Settings = json.RawMessage(`{"a":null,"z":9007199254740993}`)
	set.LSPServers["lua"] = lua
	saveAndCheck(t, path, set, source)

	set.LSPServers["go"] = LSPServer{Command: []string{"gopls", "serve"}, Disabled: true}
	want := strings.Replace(source, `["gopls"]`, `{"command":["gopls","serve"],"disabled":true}`, 1)
	saveAndCheck(t, path, set, want)
	saveAndCheck(t, path, set, want)
}
