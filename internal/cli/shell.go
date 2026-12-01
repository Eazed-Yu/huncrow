package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// ShellCommandPath is the installation path for the macOS shell command.
const ShellCommandPath = "/usr/local/bin/huncrow"

var (
	ErrConflict     = errors.New("cli: shell command path is already in use")
	ErrNotOurs      = errors.New("cli: shell command does not point to this executable")
	ErrNotInstalled = errors.New("cli: application is not installed in a stable location")
	ErrCanceled     = errors.New("cli: administrator authorization was canceled")
)

// Status describes the installed shell command. Its zero value means the path
// is absent. Target is the raw destination of a conflicting symlink and is
// empty when a different kind of entry occupies the path.
type Status struct {
	Installed bool
	Conflict  bool
	Target    string
}

// ShellCommandStatus inspects link without changing the filesystem.
func ShellCommandStatus(link, exe string) (Status, error) {
	link, exe, err := absoluteShellPaths(link, exe)
	if err != nil {
		return Status{}, err
	}
	return shellCommandStatus(link, exe)
}

func shellCommandStatus(link, exe string) (Status, error) {
	entry, err := os.Lstat(link)
	if errors.Is(err, fs.ErrNotExist) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	if entry.Mode()&os.ModeSymlink == 0 {
		return Status{Conflict: true}, nil
	}
	target, err := os.Readlink(link)
	if err != nil {
		return Status{}, err
	}
	if target == exe {
		return Status{Installed: true}, nil
	}
	// Stat detects dangling links and loops before resolving relative targets.
	_, err = os.Stat(link)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
		return Status{Conflict: true, Target: target}, nil
	}
	if err != nil {
		return Status{}, err
	}
	actual, err := filepath.EvalSymlinks(link)
	if err != nil {
		return Status{}, err
	}
	expected, err := filepath.EvalSymlinks(exe)
	if errors.Is(err, fs.ErrNotExist) {
		return Status{Conflict: true, Target: target}, nil
	}
	if err != nil {
		return Status{}, err
	}
	// Compare destinations, since a hard link elsewhere can share the inode.
	if actual == expected {
		return Status{Installed: true}, nil
	}
	return Status{Conflict: true, Target: target}, nil
}

// InstallShellCommand makes link a symlink to exe, replacing a symlink to
// anywhere else; any other entry at link returns ErrConflict. It requests
// administrator privileges through elev only when the direct attempt
// encounters a permission error.
func InstallShellCommand(ctx context.Context, link, exe string, elev Elevator) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	link, exe, err := absoluteShellPaths(link, exe)
	if err != nil {
		return err
	}
	if err := validateShellExecutable(exe); err != nil {
		return err
	}
	if link == exe {
		return ErrConflict
	}
	err = installShellCommand(ctx, link, exe)
	if elev == nil || !errors.Is(err, fs.ErrPermission) {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return shellScriptError(elev.RunAdmin(ctx, installShellScript(link, exe)), installConflictDiagnostic, ErrConflict)
}

func installShellCommand(ctx context.Context, link, exe string) error {
	status, err := shellCommandStatus(link, exe)
	if err != nil || status.Installed {
		return err
	}
	if status.Conflict {
		// A symlink elsewhere, as of an earlier location of the app, is
		// replaced; other entries are the user's.
		if status.Target == "" {
			return ErrConflict
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := syscall.Unlink(link); err != nil {
			return &os.PathError{Op: "unlink", Path: link, Err: err}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err = os.Symlink(exe, link)
	if errors.Is(err, fs.ErrExist) {
		status, err := shellCommandStatus(link, exe)
		if err != nil || status.Installed {
			return err
		}
		return ErrConflict
	}
	return err
}

// UninstallShellCommand removes only a symlink to exe. An absent command or
// a conflicting filesystem entry returns ErrNotOurs.
func UninstallShellCommand(ctx context.Context, link, exe string, elev Elevator) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	link, exe, err := absoluteShellPaths(link, exe)
	if err != nil {
		return err
	}
	err = uninstallShellCommand(ctx, link, exe)
	if elev == nil || !errors.Is(err, fs.ErrPermission) {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return shellScriptError(elev.RunAdmin(ctx, uninstallShellScript(link, exe)), notOursDiagnostic, ErrNotOurs)
}

func uninstallShellCommand(ctx context.Context, link, exe string) error {
	status, err := shellCommandStatus(link, exe)
	if err != nil {
		return err
	}
	if !status.Installed {
		return ErrNotOurs
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Unlink cannot remove a directory that replaced link after inspection.
	if err := syscall.Unlink(link); err != nil {
		return &os.PathError{Op: "unlink", Path: link, Err: err}
	}
	return nil
}

func absoluteShellPaths(link, exe string) (string, string, error) {
	if link == "" || exe == "" || strings.ContainsRune(link, 0) || strings.ContainsRune(exe, 0) {
		return "", "", fmt.Errorf("cli: invalid shell command path or executable: %w", fs.ErrInvalid)
	}
	link, err := filepath.Abs(link)
	if err != nil {
		return "", "", err
	}
	exe, err = filepath.Abs(exe)
	return link, exe, err
}

// Executable returns the absolute, symlink-resolved application executable.
// Launches from App Translocation or a mounted volume return ErrNotInstalled.
func Executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if unstableExecutablePath(exe) {
		return "", ErrNotInstalled
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	if unstableExecutablePath(resolved) {
		return "", ErrNotInstalled
	}
	return resolved, nil
}

func validateShellExecutable(exe string) error {
	if unstableExecutablePath(exe) {
		return ErrNotInstalled
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if unstableExecutablePath(resolved) {
		return ErrNotInstalled
	}
	return nil
}

func unstableExecutablePath(exe string) bool {
	exe = filepath.ToSlash(filepath.Clean(exe))
	return exe == "/Volumes" || strings.HasPrefix(exe, "/Volumes/") ||
		((strings.HasPrefix(exe, "/private/var/folders/") || strings.HasPrefix(exe, "/var/folders/")) &&
			strings.Contains(exe+"/", "/AppTranslocation/"))
}
