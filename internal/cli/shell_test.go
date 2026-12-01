package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type shellElevatorFunc func(context.Context, string) error

func (f shellElevatorFunc) RunAdmin(ctx context.Context, script string) error {
	return f(ctx, script)
}

func rejectShellElevation(t *testing.T) Elevator {
	t.Helper()
	return shellElevatorFunc(func(context.Context, string) error {
		t.Fatal("unexpected administrator request")
		return nil
	})
}

func TestShellCommandLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows symlink creation may require developer mode")
	}
	root := t.TempDir()
	exe := filepath.Join(root, `应用 '"\$`)
	link := filepath.Join(root, "missing", "bin", "huncrow")
	elev := rejectShellElevation(t)
	if err := os.WriteFile(exe, []byte("executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	checkShellStatus(t, link, exe, Status{})
	if err := InstallShellCommand(t.Context(), link, exe, elev); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(link); err != nil || target != exe {
		t.Fatalf("Readlink = %q, %v, want %q", target, err, exe)
	}
	checkShellStatus(t, link, exe, Status{Installed: true})
	before, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if err := InstallShellCommand(t.Context(), link, exe, elev); err != nil {
		t.Fatal(err)
	}
	after, err := os.Lstat(link)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("existing link was recreated: %v", err)
	}
	if err := UninstallShellCommand(t.Context(), link, exe, elev); err != nil {
		t.Fatal(err)
	}
	checkShellStatus(t, link, exe, Status{})
	if err := UninstallShellCommand(t.Context(), link, exe, elev); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("uninstall absent link = %v, want ErrNotOurs", err)
	}
	if _, err := os.Stat(exe); err != nil {
		t.Fatal(err)
	}
}

func TestShellCommandConflicts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows symlink creation may require developer mode")
	}
	for _, kind := range []string{"file", "directory", "dangling link", "relative link", "link to different hard link"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			link, exe := filepath.Join(root, "huncrow"), filepath.Join(root, "exe")
			elev := rejectShellElevation(t)
			if err := os.WriteFile(exe, nil, 0o755); err != nil {
				t.Fatal(err)
			}
			want := Status{Conflict: true}
			var err error
			switch kind {
			case "file":
				err = os.WriteFile(link, nil, 0o644)
			case "directory":
				err = os.Mkdir(link, 0o755)
			case "dangling link":
				want.Target = "other missing target"
				err = os.Symlink(want.Target, link)
			case "relative link":
				want = Status{Installed: true}
				err = os.Symlink("exe", link)
			case "link to different hard link":
				want.Target = filepath.Join(root, "alternate")
				if err := os.Link(exe, want.Target); err != nil {
					t.Fatal(err)
				}
				err = os.Symlink(want.Target, link)
			}
			if err != nil {
				t.Fatal(err)
			}
			checkShellStatus(t, link, exe, want)
			if want.Installed {
				if err := UninstallShellCommand(t.Context(), link, exe, elev); err != nil {
					t.Fatal(err)
				}
				checkShellStatus(t, link, exe, Status{})
				return
			}
			if err := UninstallShellCommand(t.Context(), link, exe, elev); !errors.Is(err, ErrNotOurs) {
				t.Fatalf("uninstall = %v, want ErrNotOurs", err)
			}
			checkShellStatus(t, link, exe, want)
			if want.Target != "" {
				// A symlink elsewhere is replaced.
				if err := InstallShellCommand(t.Context(), link, exe, elev); err != nil {
					t.Fatalf("install over a symlink = %v", err)
				}
				checkShellStatus(t, link, exe, Status{Installed: true})
				return
			}
			if err := InstallShellCommand(t.Context(), link, exe, elev); !errors.Is(err, ErrConflict) {
				t.Fatalf("install = %v, want ErrConflict", err)
			}
			checkShellStatus(t, link, exe, want)
		})
	}
}

func TestShellCommandElevation(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Geteuid() == 0 {
		t.Skip("requires unprivileged macOS for permission failures and native tools")
	}
	for _, operation := range []string{"install", "install over link", "uninstall", "install conflict", "uninstall conflict", "cancel"} {
		t.Run(operation, func(t *testing.T) {
			root := t.TempDir()
			exe := filepath.Join(root, "执行 '路径\" \\ and $()\n")
			dir := filepath.Join(root, "只读 '路径\" \\")
			link := filepath.Join(dir, "huncrow")
			if err := os.WriteFile(exe, nil, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			change := InstallShellCommand
			if strings.HasPrefix(operation, "uninstall") {
				change = UninstallShellCommand
				if err := os.Symlink(exe, link); err != nil {
					t.Fatal(err)
				}
			}
			chmodShellDirectory(t, dir, 0o555)
			t.Cleanup(func() { chmodShellDirectory(t, dir, 0o755) })
			if err := change(t.Context(), link, exe, nil); !errors.Is(err, fs.ErrPermission) {
				t.Fatalf("operation without elevator = %v, want permission error", err)
			}
			calls := 0
			elev := shellElevatorFunc(func(ctx context.Context, script string) error {
				calls++
				if operation == "cancel" {
					return ErrCanceled
				}
				chmodShellDirectory(t, dir, 0o755)
				prepareElevatedShellConflict(t, operation, link)
				return runShellWithoutAuthorization(ctx, script)
			})
			wantStatus, wantErr := elevatedShellResult(operation)
			if err := change(t.Context(), link, exe, elev); calls != 1 || !errors.Is(err, wantErr) {
				t.Fatalf("operation = %v with %d elevation calls, want %v with 1 call", err, calls, wantErr)
			}
			checkShellStatus(t, link, exe, wantStatus)
			if operation == "install conflict" {
				entries, err := os.ReadDir(link)
				if err != nil || len(entries) != 0 {
					t.Fatalf("conflicting directory was replaced or modified: %v, %v", entries, err)
				}
			}
		})
	}
}

func prepareElevatedShellConflict(t *testing.T, operation, link string) {
	t.Helper()
	var err error
	switch operation {
	case "install conflict":
		err = os.Mkdir(link, 0o755)
	case "install over link":
		err = os.Symlink("old location", link)
	case "uninstall conflict":
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		err = os.Symlink("other\n", link)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func elevatedShellResult(operation string) (Status, error) {
	switch operation {
	case "install", "install over link":
		return Status{Installed: true}, nil
	case "install conflict":
		return Status{Conflict: true}, ErrConflict
	case "uninstall conflict":
		return Status{Conflict: true, Target: "other\n"}, ErrNotOurs
	case "cancel":
		return Status{}, ErrCanceled
	default:
		return Status{}, nil
	}
}

func runShellWithoutAuthorization(ctx context.Context, script string) error {
	source := strings.TrimSuffix(administratorAppleScript(script), " with administrator privileges")
	output, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", source).CombinedOutput()
	if err != nil {
		return osascriptError(output, err)
	}
	return nil
}

func checkShellStatus(t *testing.T, link, exe string, want Status) {
	t.Helper()
	if got, err := ShellCommandStatus(link, exe); err != nil || got != want {
		t.Fatalf("ShellCommandStatus = %+v, %v, want %+v", got, err, want)
	}
}

func chmodShellDirectory(t *testing.T, dir string, mode fs.FileMode) {
	t.Helper()
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
}

func TestShellCommandCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, change := range []func(context.Context, string, string, Elevator) error{InstallShellCommand, UninstallShellCommand} {
		if err := change(ctx, "link", "exe", rejectShellElevation(t)); !errors.Is(err, context.Canceled) {
			t.Fatalf("operation with canceled context = %v, want context.Canceled", err)
		}
	}
	if err := (OSAScriptElevator{}).RunAdmin(ctx, "exit 0"); !errors.Is(err, context.Canceled) {
		t.Fatalf("RunAdmin with canceled context = %v, want context.Canceled", err)
	}
}

func TestShellCommandUnstableExecutable(t *testing.T) {
	for _, exe := range []string{
		"/private/var/folders/aa/bb/T/AppTranslocation/id/d/Huncrow.app/Contents/MacOS/huncrow",
		"/var/folders/aa/bb/T/AppTranslocation/id/d/Huncrow.app/Contents/MacOS/huncrow",
		"/Volumes/Huncrow/Huncrow.app/Contents/MacOS/huncrow",
	} {
		if !unstableExecutablePath(exe) {
			t.Fatalf("unstableExecutablePath(%q) = false", exe)
		}
		if runtime.GOOS != "windows" {
			link := filepath.Join(t.TempDir(), "huncrow")
			if err := InstallShellCommand(t.Context(), link, exe, rejectShellElevation(t)); !errors.Is(err, ErrNotInstalled) {
				t.Fatalf("install for %q = %v, want ErrNotInstalled", exe, err)
			}
			checkShellStatus(t, link, exe, Status{})
		}
	}
	for _, exe := range []string{"/VolumesBackup/Huncrow", "/Applications/AppTranslocation/Huncrow", "/private/var/folders/aa/AppTranslocationBackup/Huncrow"} {
		if unstableExecutablePath(exe) {
			t.Fatalf("unstableExecutablePath(%q) = true", exe)
		}
	}
	actual, err := Executable()
	if err != nil || !filepath.IsAbs(actual) {
		t.Fatalf("Executable = %q, %v, want absolute executable path", actual, err)
	}
}
