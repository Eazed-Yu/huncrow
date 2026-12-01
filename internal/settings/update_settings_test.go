package settings

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestUpdateDefaults(t *testing.T) {
	defaults := Defaults()
	if !defaults.UpdateAutoCheck || defaults.UpdateCheckInterval != "6h" {
		t.Fatalf("update defaults = (%v, %q), want (true, \"6h\")", defaults.UpdateAutoCheck, defaults.UpdateCheckInterval)
	}
}

func TestLoadUpdateSettings(t *testing.T) {
	path := writeSettings(t, `{"update.autoCheck": false, "update.checkInterval": "12h"}`)
	want := Defaults()
	want.UpdateAutoCheck = false
	want.UpdateCheckInterval = "12h"
	assertLoadedSettings(t, path, want, nil)
}

func TestLoadInvalidUpdateSettings(t *testing.T) {
	for _, test := range []struct {
		key, valid, invalid string
	}{
		{"update.checkInterval", `"12h"`, `"5m"`},
		{"update.checkInterval", `"12h"`, `6`},
		{"update.checkInterval", `"12h"`, `""`},
		{"update.autoCheck", `false`, `"false"`},
	} {
		t.Run(test.key+"/"+test.invalid, func(t *testing.T) {
			source := fmt.Sprintf("{\n  %q: %s,\n  %q: %s\n}\n", test.key, test.valid, test.key, test.invalid)
			got, warnings, err := Load(writeSettings(t, source))
			if err != nil || !reflect.DeepEqual(got, Defaults()) {
				t.Fatalf("Load = %+v, error = %v, want defaults", got, err)
			}
			if len(warnings) != 1 || warnings[0].Key != test.key || warnings[0].Line != 3 || warnings[0].Msg == "" {
				t.Fatalf("Load warnings = %v, want %s on line 3", warnings, test.key)
			}
		})
	}
}

func TestSaveUpdateSettingsRoundTrip(t *testing.T) {
	const source = `{
  "workbench.theme": "dark", // keep theme
}
`
	path := writeSettings(t, source)
	settings := Defaults()
	settings.Theme = ThemeDark
	assertLoadedSettings(t, path, settings, nil)
	settings.UpdateAutoCheck = false
	settings.UpdateCheckInterval = "168h"
	saveAndCheck(t, path, settings, `{
  "workbench.theme": "dark", // keep theme
  "update.autoCheck": false,
  "update.checkInterval": "168h",
}
`)
	assertLoadedSettings(t, path, settings, nil)
}

func TestUpdateInterval(t *testing.T) {
	for _, test := range []struct {
		interval string
		want     time.Duration
	}{
		{"1h", time.Hour},
		{"6h", 6 * time.Hour},
		{"12h", 12 * time.Hour},
		{"24h", 24 * time.Hour},
		{"168h", 168 * time.Hour},
		{"5m", 6 * time.Hour},
		{"60m", 6 * time.Hour},
		{"-1h", 6 * time.Hour},
		{"168H", 6 * time.Hour},
		{"", 6 * time.Hour},
	} {
		t.Run(test.interval, func(t *testing.T) {
			settings := Settings{UpdateCheckInterval: test.interval}
			if got := settings.UpdateInterval(); got != test.want {
				t.Errorf("UpdateInterval(%q) = %v, want %v", test.interval, got, test.want)
			}
		})
	}
}
