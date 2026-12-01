package app

import (
	"context"
	"errors"

	"github.com/Licoy/huncrow/internal/cli"
	"github.com/Licoy/huncrow/locales"
)

const (
	actionInstallShellCommand   = "shell.installCommand"
	actionUninstallShellCommand = "shell.uninstallCommand"
)

func (w *Workbench) changeShellCommand(install bool) {
	ctx := w.ctx
	go func() {
		err := runShellCommand(ctx, install)
		w.updateLive(func() {
			if msg := shellCommandMessage(install, err); msg != "" {
				w.toast(msg)
			}
		})
	}()
}

func runShellCommand(ctx context.Context, install bool) error {
	exe, err := cli.Executable()
	if err != nil {
		return err
	}
	elevator := cli.OSAScriptElevator{}
	if install {
		return cli.InstallShellCommand(ctx, cli.ShellCommandPath, exe, elevator)
	}
	return cli.UninstallShellCommand(ctx, cli.ShellCommandPath, exe, elevator)
}

func shellCommandMessage(install bool, err error) string {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, cli.ErrCanceled):
		return ""
	case errors.Is(err, cli.ErrNotInstalled):
		return locales.ShellAppNotInstalled()
	case errors.Is(err, cli.ErrConflict):
		return locales.ShellCommandConflict(cli.ShellCommandPath)
	case errors.Is(err, cli.ErrNotOurs):
		return locales.ShellCommandNotOurs(cli.ShellCommandPath)
	case install && err == nil:
		return locales.ShellCommandInstalled()
	case err == nil:
		return locales.ShellCommandUninstalled()
	case install:
		return locales.ShellInstallFailed(err.Error())
	default:
		return locales.ShellUninstallFailed(err.Error())
	}
}
