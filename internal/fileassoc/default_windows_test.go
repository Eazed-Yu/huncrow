package fileassoc

import (
	"context"
	"errors"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func TestWindowsDefaultRegistration(t *testing.T) {
	for _, tc := range []struct {
		name string
		read error
		want error
	}{
		{name: "registered"},
		{name: "uninstalled", read: registry.ErrNotExist},
		{name: "access denied", read: windows.ERROR_ACCESS_DENIED, want: windows.ERROR_ACCESS_DENIED},
		{name: "wrong type", read: registry.ErrUnexpectedType, want: registry.ErrUnexpectedType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &windowsDefaultBackend{
				cfg: Config{Name: "Huncrow"},
				read: func(key, name string) (string, error) {
					if key != `Software\RegisteredApplications` || name != "Huncrow" {
						t.Fatalf("read %q value %q", key, name)
					}
					return `Software\Huncrow\Capabilities`, tc.read
				},
			}
			got, err := b.whenRegistered(t.Context())
			if (got != nil) != (tc.read == nil) || !errors.Is(err, tc.want) {
				t.Fatalf("backend available = %t, err = %v, want %t, %v", got != nil, err, tc.read == nil, tc.want)
			}
		})
	}
}

func TestWindowsDefaultCount(t *testing.T) {
	const prefix = `Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.`
	values := map[string]string{
		`go\UserChoiceLatest\ProgId`:    "COM.HUNCROW.APP.GO",
		`go\UserChoice`:                 "OtherApp.Go",
		`txt\UserChoiceLatest\ProgId`:   "OtherApp.Txt",
		`txt\UserChoice`:                "com.huncrow.app.txt",
		`md\UserChoice`:                 "com.huncrow.app.md",
		`empty\UserChoiceLatest\ProgId`: "",
		`empty\UserChoice`:              "com.huncrow.app.empty",
	}
	b := &windowsDefaultBackend{
		cfg: Config{
			Identifier:   "com.huncrow.app",
			Associations: []Association{{Ext: []string{"go", "txt", "md", "missing", "empty"}}},
		},
		read: func(key, name string) (string, error) {
			path, ok := strings.CutPrefix(key, prefix)
			if !ok || name != "ProgId" {
				t.Fatalf("unexpected read of %q value %q", key, name)
			}
			if value, ok := values[path]; ok {
				return value, nil
			}
			return "", registry.ErrNotExist
		},
	}
	if count, total, err := b.countDefaults(t.Context()); count != 2 || total != 5 || err != nil {
		t.Fatalf("countDefaults() = %d, %d, %v, want 2, 5, nil", count, total, err)
	}
}

func TestWindowsDefaultModernChoiceError(t *testing.T) {
	for _, want := range []error{registry.ErrUnexpectedType, windows.ERROR_ACCESS_DENIED} {
		b := &windowsDefaultBackend{
			cfg: Config{Associations: []Association{{Ext: []string{"go"}}}},
			read: func(key, name string) (string, error) {
				if !strings.HasSuffix(key, `\UserChoiceLatest\ProgId`) {
					t.Fatalf("unexpected fallback to %q", key)
				}
				return "", want
			},
		}
		if _, _, err := b.countDefaults(t.Context()); !errors.Is(err, want) {
			t.Fatalf("countDefaults() returned %v, want %v", err, want)
		}
	}
}

func TestWindowsDefaultSettings(t *testing.T) {
	var launchErr error
	b := &windowsDefaultBackend{
		cfg: Config{Name: "Huncrow + 文档&?=%/#"},
		launch: func(_ context.Context, uri string) error {
			const want = "ms-settings:defaultapps?registeredAppUser=Huncrow%20%2B%20%E6%96%87%E6%A1%A3%26%3F%3D%25%2F%23"
			if uri != want {
				t.Fatalf("URI = %q, want %q", uri, want)
			}
			return launchErr
		},
	}
	if got, err := b.makeDefault(t.Context()); got != OutcomeSystemSettings || err != nil {
		t.Fatalf("makeDefault() = %v, %v, want OutcomeSystemSettings, nil", got, err)
	}
	launchErr = windows.ERROR_ACCESS_DENIED
	if _, err := b.makeDefault(t.Context()); !errors.Is(err, launchErr) {
		t.Fatalf("makeDefault() returned %v, want %v", err, launchErr)
	}
}
