//go:build !android

package fileassoc

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLinuxDesktopID(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"Huncrow", "huncrow.desktop"},
		{"  Huncrow Editor 2! ", "huncrow-editor-2.desktop"},
		{"/My__APP/--.007", "my-app-007.desktop"},
		{"Z", "z.desktop"},
		{"---", "app.desktop"},
		{"", "app.desktop"},
	} {
		if got := linuxDesktopID(tc.name); got != tc.want {
			t.Errorf("linuxDesktopID(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestLinuxDataDirs(t *testing.T) {
	t.Setenv("HOME", "/test/home")
	t.Setenv("XDG_DATA_HOME", "relative/user")
	t.Setenv("XDG_DATA_DIRS", "relative/one:/test/system::/test/other:relative/two")
	if got, want := linuxDataDirs(), []string{"/test/home/.local/share", "/test/system", "/test/other"}; !slices.Equal(got, want) {
		t.Errorf("linuxDataDirs() = %v, want %v", got, want)
	}
	t.Setenv("XDG_DATA_HOME", "/test/user")
	t.Setenv("XDG_DATA_DIRS", "")
	if got, want := linuxDataDirs(), []string{"/test/user", "/usr/local/share", "/usr/share"}; !slices.Equal(got, want) {
		t.Errorf("linuxDataDirs() = %v, want %v", got, want)
	}
}

func TestLinuxDefaults(t *testing.T) {
	log := fakeXDGMime(t, `
case "$1:$3" in
    query:text/markdown) printf ' huncrow.desktop\n' ;;
    query:text/x-go)
        if [ -f "$TEST_FILEASSOC_LOG.applied" ]; then printf 'huncrow.desktop\n'; fi ;;
    default:text/x-go) printf 'applied\n' > "$TEST_FILEASSOC_LOG.applied" ;;
    *) exit 9 ;;
esac`)
	writeLinuxDesktopEntry(t, os.Getenv("XDG_DATA_DIRS"))
	d := NewDefaulter(linuxTestConfig())
	want := Status{State: StatePartial, Default: 2, Total: 3, Confirm: ConfirmNone, Groups: []GroupStatus{
		{Name: "Markdown", Ext: []string{"md", "markdown"}, State: StateAll, Default: 2, Total: 2},
		{Name: "Go", Ext: []string{"go"}, State: StateNone, Total: 1, Pending: 1},
	}}
	if got, err := d.Status(t.Context()); !reflect.DeepEqual(got, want) || err != nil {
		t.Fatalf("Status() = %+v, %v, want %+v", got, err, want)
	}
	if got, err := d.MakeDefault(t.Context(), nil, nil); got != OutcomeApplied || err != nil {
		t.Fatalf("MakeDefault() = %v, %v, want OutcomeApplied", got, err)
	}
	if got, err := d.MakeDefault(t.Context(), nil, func(done, total int) {
		t.Errorf("progress(%d, %d) with all MIME types already default", done, total)
	}); got != OutcomeApplied || err != nil {
		t.Fatalf("MakeDefault() after applying = %v, %v, want OutcomeApplied", got, err)
	}
	checkLinuxCommands(t, log, []string{
		"query default text/markdown",
		"query default text/x-go",
		"query default text/markdown",
		"query default text/x-go",
		"default huncrow.desktop text/x-go",
		"query default text/x-go",
		"query default text/markdown",
		"query default text/x-go",
	})
}

func TestLinuxSelectedDefaults(t *testing.T) {
	log := fakeXDGMime(t, `
case "$*" in
    'query default text/x-go'|'query default application/json')
        if [ -f "$TEST_FILEASSOC_LOG.applied" ]; then printf 'huncrow.desktop\n'; fi ;;
    'default huncrow.desktop text/x-go application/json')
        printf 'applied\n' > "$TEST_FILEASSOC_LOG.applied" ;;
    *) exit 9 ;;
esac`)
	writeLinuxDesktopEntry(t, os.Getenv("XDG_DATA_HOME"))
	cfg := linuxTestConfig()
	cfg.Associations = append(cfg.Associations,
		Association{Name: "Go alias", Ext: []string{"gosrc"}, MimeType: "TEXT/X-GO"},
		Association{Name: "JSON", Ext: []string{"json"}, MimeType: "application/json"},
	)
	d := NewDefaulter(cfg)
	var calls [][2]int
	got, err := d.MakeDefault(t.Context(), []string{"Go", "Go alias", "JSON"}, func(done, total int) {
		calls = append(calls, [2]int{done, total})
	})
	if got != OutcomeApplied || err != nil {
		t.Fatalf("MakeDefault() = %v, %v, want OutcomeApplied", got, err)
	}
	if want := [][2]int{{2, 2}}; !slices.Equal(calls, want) {
		t.Errorf("progress calls = %v, want %v", calls, want)
	}
	checkLinuxCommands(t, log, []string{
		"query default text/x-go",
		"query default application/json",
		"default huncrow.desktop text/x-go application/json",
		"query default text/x-go",
		"query default application/json",
	})
}

func TestLinuxUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name       string
		install    bool
		executable string
	}{
		{name: "desktop entry missing", executable: "exit 9"},
		{name: "xdg-mime missing", install: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := fakeXDGMime(t, tc.executable)
			if tc.install {
				writeLinuxDesktopEntry(t, os.Getenv("XDG_DATA_HOME"))
			}
			d := NewDefaulter(linuxTestConfig())
			if got, err := d.Status(t.Context()); !reflect.DeepEqual(got, Status{State: StateUnavailable, Total: 3}) || err != nil {
				t.Fatalf("Status() = %+v, %v, want StateUnavailable without error", got, err)
			}
			if _, err := d.MakeDefault(t.Context(), nil, nil); !errors.Is(err, errDefaultUnavailable) {
				t.Fatalf("MakeDefault() error = %v, want errDefaultUnavailable", err)
			}
			checkLinuxCommands(t, log, nil)
		})
	}
}

func TestLinuxDesktopEntryError(t *testing.T) {
	log := fakeXDGMime(t, "exit 9")
	entry := writeLinuxDesktopEntry(t, os.Getenv("XDG_DATA_HOME"))
	if err := os.Remove(entry); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(entry), entry); err != nil {
		t.Fatal(err)
	}
	d := NewDefaulter(linuxTestConfig())
	if _, err := d.Status(t.Context()); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("Status() error = %v, want ELOOP", err)
	}
	checkLinuxCommands(t, log, nil)
}

func TestLinuxCommandError(t *testing.T) {
	log := fakeXDGMime(t, `
case "$*" in
    'query default text/x-go') exit 0 ;;
esac
printf 'permission denied by xdg-mime\n' >&2
exit 5`)
	writeLinuxDesktopEntry(t, os.Getenv("XDG_DATA_HOME"))
	d := NewDefaulter(linuxTestConfig())
	_, queryErr := d.Status(t.Context())
	_, setErr := d.MakeDefault(t.Context(), []string{"Go"}, nil)
	for _, err := range []error{queryErr, setErr} {
		if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 5 || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("xdg-mime error = %v, want exit code 5 and stderr", err)
		}
	}
	checkLinuxCommands(t, log, []string{
		"query default text/markdown",
		"query default text/x-go",
		"default huncrow.desktop text/x-go",
	})
}

func TestLinuxSetUnverifiedDefault(t *testing.T) {
	log := fakeXDGMime(t, `
case "$1:$3" in
    query:text/markdown) printf 'other.desktop\n' ;;
    query:text/x-go)
        if [ -f "$TEST_FILEASSOC_LOG.applied" ]; then printf 'huncrow.desktop\n'; fi ;;
    default:text/markdown) printf 'applied\n' > "$TEST_FILEASSOC_LOG.applied" ;;
    *) exit 9 ;;
esac`)
	writeLinuxDesktopEntry(t, os.Getenv("XDG_DATA_HOME"))
	d := NewDefaulter(linuxTestConfig())
	if _, err := d.MakeDefault(t.Context(), nil, func(done, total int) {
		t.Errorf("progress(%d, %d) after verification failed", done, total)
	}); err == nil || !strings.Contains(err.Error(), "did not set huncrow.desktop as default for text/markdown") {
		t.Fatalf("MakeDefault() error = %v, want rejected default", err)
	}
	checkLinuxCommands(t, log, []string{
		"query default text/markdown",
		"query default text/x-go",
		"default huncrow.desktop text/markdown text/x-go",
		"query default text/markdown",
		"query default text/x-go",
	})
}

func TestLinuxEmptyAssociations(t *testing.T) {
	log := fakeXDGMime(t, "exit 9")
	writeLinuxDesktopEntry(t, os.Getenv("XDG_DATA_HOME"))
	d := NewDefaulter(Config{Name: "Huncrow"})
	if got, err := d.Status(t.Context()); !reflect.DeepEqual(got, Status{State: StateNone}) || err != nil {
		t.Fatalf("Status() = %+v, %v, want StateNone", got, err)
	}
	if got, err := d.MakeDefault(t.Context(), nil, nil); got != OutcomeApplied || err != nil {
		t.Fatalf("MakeDefault() = %v, %v, want OutcomeApplied", got, err)
	}
	checkLinuxCommands(t, log, nil)
}

func TestLinuxInvalidMIME(t *testing.T) {
	log := fakeXDGMime(t, "exit 9")
	writeLinuxDesktopEntry(t, os.Getenv("XDG_DATA_HOME"))
	cfg := linuxTestConfig()
	cfg.Associations[1].MimeType = "--help"
	d := NewDefaulter(cfg)
	if _, err := d.MakeDefault(t.Context(), nil, nil); err == nil || !strings.Contains(err.Error(), "invalid MIME type") {
		t.Fatalf("MakeDefault() error = %v, want invalid MIME type", err)
	}
	checkLinuxCommands(t, log, nil)
}

func TestLinuxCommandCanceled(t *testing.T) {
	log := fakeXDGMime(t, `
printf 'waiting for desktop\n' >&2
printf 'started\n' > "$TEST_FILEASSOC_LOG.started"
exec /bin/sleep 5`)
	writeLinuxDesktopEntry(t, os.Getenv("XDG_DATA_HOME"))
	d := NewDefaulter(linuxTestConfig())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := d.Status(ctx)
		done <- err
	}()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		_, err := os.Stat(log + ".started")
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			t.Fatalf("Status() returned before fake xdg-mime started: %v", err)
		case <-ctx.Done():
			t.Fatal("fake xdg-mime did not start before the deadline")
		case <-ticker.C:
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "waiting for desktop") {
		t.Fatalf("Status() error = %v, want canceled running command and stderr", err)
	}
	checkLinuxCommands(t, log, []string{"query default text/markdown"})
}

func TestLinuxQueuedSetCanceled(t *testing.T) {
	log := fakeXDGMime(t, "exit 9")
	writeLinuxDesktopEntry(t, os.Getenv("XDG_DATA_HOME"))
	linuxDefaultWrite <- struct{}{}
	defer func() { <-linuxDefaultWrite }()
	d := NewDefaulter(linuxTestConfig())
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	if _, err := d.MakeDefault(ctx, nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("MakeDefault() error = %v, want deadline while waiting to set default", err)
	}
	checkLinuxCommands(t, log, nil)
}

func linuxTestConfig() Config {
	return Config{Name: "Huncrow", Associations: []Association{
		{Name: "Markdown", Ext: []string{"md", "markdown"}, MimeType: "text/markdown"},
		{Name: "Go", Ext: []string{"go"}, MimeType: "text/x-go"},
	}}
}

func fakeXDGMime(t *testing.T, behavior string) string {
	t.Helper()
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(root, "commands")
	t.Setenv("PATH", bin)
	t.Setenv("HOME", root)
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("XDG_DATA_DIRS", filepath.Join(root, "system"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("TEST_FILEASSOC_LOG", log)
	if err := os.WriteFile(log, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if behavior != "" {
		script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TEST_FILEASSOC_LOG\"\n" + behavior + "\n"
		if err := os.WriteFile(filepath.Join(bin, "xdg-mime"), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return log
}

func writeLinuxDesktopEntry(t *testing.T, dir string) string {
	t.Helper()
	applications := filepath.Join(dir, "applications")
	if err := os.MkdirAll(applications, 0o700); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(applications, "huncrow.desktop")
	if err := os.WriteFile(entry, []byte("[Desktop Entry]\nType=Application\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return entry
}

func checkLinuxCommands(t *testing.T, log string, want []string) {
	t.Helper()
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(data)); got != strings.Join(want, "\n") {
		t.Errorf("xdg-mime commands = %q, want %q", got, want)
	}
}
