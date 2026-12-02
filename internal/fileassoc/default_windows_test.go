package fileassoc

import (
	"context"
	"errors"
	"reflect"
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

func TestWindowsDefaultGroups(t *testing.T) {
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
			Identifier: "com.huncrow.app",
			Associations: []Association{
				{Name: "Go", Ext: []string{"go"}},
				{Name: "Documents", Ext: []string{"txt", "md"}},
				{Name: "Other", Ext: []string{"missing", "empty"}},
			},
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
	d := NewDefaulter(b.cfg)
	d.open = func(context.Context, Config) (defaultBackend, error) { return b, nil }
	want := Status{
		State: StatePartial, Default: 2, Total: 5, Confirm: ConfirmSystemSettings,
		Groups: []GroupStatus{
			{Name: "Go", Ext: []string{"go"}, State: StateAll, Default: 1, Total: 1},
			{Name: "Documents", Ext: []string{"txt", "md"}, State: StatePartial, Default: 1, Total: 2},
			{Name: "Other", Ext: []string{"missing", "empty"}, State: StateNone, Total: 2},
		},
	}
	if got, err := d.Status(t.Context()); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Status() = %+v, %v, want %+v, nil", got, err, want)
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
		if _, err := b.groupStatuses(t.Context()); !errors.Is(err, want) {
			t.Fatalf("groupStatuses() returned %v, want %v", err, want)
		}
	}
}

func TestWindowsDefaultSettings(t *testing.T) {
	const appName = "Huncrow + 文档&?=%/#"
	d := NewDefaulter(Config{Name: appName, Associations: []Association{
		{Name: "Go", Ext: []string{"go"}},
		{Name: "Markdown", Ext: []string{"md"}},
	}})
	var launchErr error
	launches := 0
	d.open = func(ctx context.Context, cfg Config) (defaultBackend, error) {
		b := &windowsDefaultBackend{
			cfg: cfg,
			read: func(key, name string) (string, error) {
				if key != RegisteredApplicationsKey || name != appName {
					t.Fatalf("unexpected read of %q value %q", key, name)
				}
				return `Software\Huncrow\Capabilities`, nil
			},
			launch: func(_ context.Context, uri string) error {
				const want = "ms-settings:defaultapps?registeredAppUser=Huncrow%20%2B%20%E6%96%87%E6%A1%A3%26%3F%3D%25%2F%23"
				if uri != want {
					t.Fatalf("URI = %q, want %q", uri, want)
				}
				launches++
				return launchErr
			},
		}
		return b.whenRegistered(ctx)
	}
	progress := func(int, int) { t.Fatal("Windows reported progress for opening settings") }
	for _, names := range [][]string{nil, {"Markdown"}} {
		if got, err := d.MakeDefault(t.Context(), names, progress); got != OutcomeSystemSettings || err != nil {
			t.Fatalf("MakeDefault(%v) = %v, %v, want OutcomeSystemSettings, nil", names, got, err)
		}
	}
	if launches != 2 {
		t.Fatalf("settings launched %d times, want 2", launches)
	}
	launchErr = windows.ERROR_ACCESS_DENIED
	if _, err := d.MakeDefault(t.Context(), nil, nil); !errors.Is(err, launchErr) {
		t.Fatalf("MakeDefault() returned %v, want %v", err, launchErr)
	}
}
