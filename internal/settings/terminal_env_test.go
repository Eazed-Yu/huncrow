package settings

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadInvalidTerminalEnv(t *testing.T) {
	for _, test := range []struct{ value, message string }{
		{`{"":"value"}`, "variable names"},
		{`{"BAD=NAME":"value"}`, "variable names"},
		{`{"BAD\u0000NAME":"value"}`, "variable names"},
		{`{"NAME":"bad\u0000value"}`, "variable values"},
		{`{"NUMBER":42}`, "cannot unmarshal"},
		{`{"MISSING":null}`, "null is not supported"},
		{`null`, "null is not supported"},
	} {
		t.Run(test.value, func(t *testing.T) {
			const prior = "{\n  \"terminal.env\": {\"NAME\": \"value\"},\n  \"terminal.env\": "
			got, warnings, err := Load(writeSettings(t, prior+test.value+"\n}\n"))
			if err != nil || !reflect.DeepEqual(got, Defaults()) {
				t.Fatalf("Load = %+v, error = %v, want defaults", got, err)
			}
			if len(warnings) != 1 || warnings[0].Key != "terminal.env" || warnings[0].Line != 3 || !strings.Contains(warnings[0].Msg, test.message) {
				t.Fatalf("warnings = %v, want terminal.env on line 3 with %q", warnings, test.message)
			}
		})
	}
}

func TestSaveTerminalEnvRoundTrip(t *testing.T) {
	const want = `{
  "terminal.env": {
    "EMPTY": "",
    "PATH": "${env:PATH}:/opt/bin",
    "VSCODE_PYENV_ENV": "venv"
  }
}
`
	path := filepath.Join(t.TempDir(), "settings.jsonc")
	settings := Defaults()
	settings.TerminalEnv = map[string]string{"VSCODE_PYENV_ENV": "venv", "PATH": "${env:PATH}:/opt/bin", "EMPTY": ""}
	saveAndCheck(t, path, settings, want)
	assertLoadedSettings(t, path, settings, nil)
	saveAndCheck(t, path, settings, want)
}
