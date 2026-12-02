package lspinstall

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Licoy/huncrow/internal/shellenv"
)

func (in *Installer) lookPath(name string) (string, error) {
	if runtime.GOOS != "windows" {
		return shellenv.LookPath(in.env, name)
	}
	path, err := shellenv.LookPath(in.env, name+".exe")
	if err == nil && !strings.EqualFold(filepath.Ext(path), ".exe") {
		return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	return path, err
}

func (in *Installer) command(ctx context.Context, executable string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Env = in.env
	cmd.WaitDelay = time.Second
	configureProcess(cmd)
	return cmd
}

func (in *Installer) installGo(ctx context.Context, path, version string, report func(Progress)) (string, error) {
	goPath, err := in.lookPath("go")
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNeedsGo, err)
	}
	report(Progress{Stage: StageInstall})
	cmd := in.command(ctx, goPath, "install", "golang.org/x/tools/gopls@"+version)
	cmd.Dir = path
	cmd.Env = append(cmd.Environ(), "GOBIN="+filepath.Join(path, "bin"))
	if _, err := runCommand(ctx, cmd); err != nil {
		return "", err
	}
	executable := "gopls"
	if in.platform.GOOS == "windows" {
		executable += ".exe"
	}
	return filepath.Join("bin", executable), nil
}

func runCommand(ctx context.Context, cmd *exec.Cmd) (string, error) {
	var stdout, stderr outputTail
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		err = errors.Join(ctx.Err(), err)
		output := strings.TrimSpace(string(stdout) + "\n" + string(stderr))
		if output == "" {
			return "", fmt.Errorf("%s: %w", filepath.Base(cmd.Path), err)
		}
		return "", fmt.Errorf("%s: %w\n%s", filepath.Base(cmd.Path), err, output)
	}
	return string(stdout), nil
}

type outputTail []byte

func (tail *outputTail) Write(data []byte) (int, error) {
	const limit = 4 << 10
	if len(data) >= limit {
		*tail = append((*tail)[:0], data[len(data)-limit:]...)
	} else {
		overflow := max(0, len(*tail)+len(data)-limit)
		kept := copy(*tail, (*tail)[overflow:])
		*tail = append((*tail)[:kept], data...)
	}
	return len(data), nil
}
