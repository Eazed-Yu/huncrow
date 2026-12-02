package fileassoc

import (
	"reflect"
	"testing"
)

func TestRunInstaller(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		code int
		ok   bool
	}{
		{"ordinary invocation", nil, 0, false},
		{"different flag", []string{"--help"}, 0, false},
		{"flag after argument separator", []string{"--", InstallerFlag, "register"}, 0, false},
		{"missing operation", []string{InstallerFlag}, 2, true},
		{"invalid operation", []string{InstallerFlag, "REGISTER"}, 2, true},
		{"extra argument", []string{InstallerFlag, "register", "note.go"}, 0, false},
		{"register accepted", []string{InstallerFlag, "register"}, 1, true},
		{"unregister accepted", []string{InstallerFlag, "unregister"}, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Invalid config fails before either command can touch the registry.
			if code, ok := RunInstaller(tc.args, nil); code != tc.code || ok != tc.ok {
				t.Errorf("RunInstaller(%q) = (%d, %t), want (%d, %t)", tc.args, code, ok, tc.code, tc.ok)
			}
		})
	}
}

func TestRegistrationValues(t *testing.T) {
	const exe = `C:\Program Files\Example App\Example App.exe`
	const capabilities = `Software\Example App\Capabilities`
	for _, tc := range []struct {
		name        string
		linux       string
		description string
	}{
		{"Linux comment", `,"linux":{"comment":"A code editor"}`, "A code editor"},
		{"no Linux comment", "", "Example App"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := `{"name":"Example App","identifier":"com.ex-ample.app","fileAssociations":[{"ext":["GO","mod"]}]` + tc.linux + `}`
			got, err := registrationValues([]byte(config), exe)
			if err != nil {
				t.Fatal(err)
			}
			want := registration{
				capabilities: registryValues{capabilities, []registryValue{
					{"ApplicationName", "Example App"},
					{"ApplicationDescription", tc.description},
					{"ApplicationIcon", `"C:\Program Files\Example App\Example App.exe",0`},
				}},
				associations: registryValues{capabilities + `\FileAssociations`, []registryValue{
					{".go", "com.example.app.go"},
					{".mod", "com.example.app.mod"},
				}},
				application: registryValue{"Example App", capabilities},
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("registrationValues() = %+v, want %+v", got, want)
			}
		})
	}
	if RegisteredApplicationsKey != `Software\RegisteredApplications` {
		t.Errorf("RegisteredApplicationsKey = %q", RegisteredApplicationsKey)
	}
}
