package fileassoc

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// InstallerFlag is the hidden flag the Windows installer passes to the app.
const InstallerFlag = "--installer-file-assoc"

// RegisteredApplicationsKey is the current-user registry key that lists apps
// installed for the Windows default apps settings.
const RegisteredApplicationsKey = `Software\RegisteredApplications`

// RegisteredApplicationName returns this app's value name in RegisteredApplications.
func (c Config) RegisteredApplicationName() string { return c.Name }

// RunInstaller handles the installer's hidden register|unregister command.
// It returns 0 on success, 1 on failure, and 2 for an invalid operation.
// ok is false for ordinary application arguments.
func RunInstaller(args []string, appConfig []byte) (code int, ok bool) {
	if len(args) == 0 || len(args) > 2 || args[0] != InstallerFlag {
		return 0, false
	}
	if len(args) != 2 || (args[1] != "register" && args[1] != "unregister") {
		return 2, true
	}
	exe, err := os.Executable()
	if err == nil {
		var data registration
		data, err = registrationValues(appConfig, exe)
		if err == nil {
			err = updateRegistration(args[1] == "register", data)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "file association %s: %v\n", args[1], err)
		return 1, true
	}
	return 0, true
}

type registryValue struct {
	name string
	data string
}

type registryValues struct {
	path   string
	values []registryValue
}

type registration struct {
	capabilities, associations registryValues
	application                registryValue
}

func registrationValues(appConfig []byte, exe string) (registration, error) {
	cfg, err := Parse(appConfig)
	if err != nil {
		return registration{}, err
	}
	name := cfg.RegisteredApplicationName()
	if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\\\x00") {
		return registration{}, fmt.Errorf("invalid application name %q", name)
	}
	var metadata struct {
		Linux struct {
			Comment string `json:"comment"`
		} `json:"linux"`
	}
	if err := json.Unmarshal(appConfig, &metadata); err != nil {
		return registration{}, err
	}
	path := `Software\` + name + `\Capabilities`
	data := registration{
		capabilities: registryValues{path, []registryValue{
			{"ApplicationName", name},
			{"ApplicationDescription", cmp.Or(metadata.Linux.Comment, name)},
			{"ApplicationIcon", `"` + exe + `",0`},
		}},
		associations: registryValues{path: path + `\FileAssociations`},
		application:  registryValue{name, path},
	}
	for _, ext := range cfg.Extensions() {
		data.associations.values = append(data.associations.values, registryValue{"." + ext, cfg.ProgID(ext)})
	}
	return data, nil
}
