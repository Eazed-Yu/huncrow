//go:build darwin || linux

package shellenv

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
)

func resolve(ctx context.Context) ([]string, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		for _, candidate := range []string{"/bin/zsh", "/bin/bash", "/bin/sh"} {
			if _, err := LookPath(nil, candidate); err == nil {
				shell = candidate
				break
			}
		}
		if shell == "" {
			return nil, fmt.Errorf("find login shell: %w", exec.ErrNotFound)
		}
	}

	marker := "HUNCROW_ENV_" + rand.Text()
	command := "printf '\\n%s\\n' '" + marker + "' && exec /usr/bin/env -0"
	out, err := runShell(ctx, shell, command)
	if err != nil {
		return nil, fmt.Errorf("resolve login shell %q: %w", shell, err)
	}
	env, found := parseEnv0(out, marker)
	if !found {
		return nil, fmt.Errorf("login shell %q did not emit the environment marker", shell)
	}
	return env, nil
}

func runShell(ctx context.Context, shell, command string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", command)
	cmd.Dir = "/"
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// Own cancellation so it also covers descendants after the shell exits.
	cmd.Cancel = nil
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	defer stdout.Close()
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	type result struct {
		out []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := io.ReadAll(stdout)
		done <- result{out, errors.Join(err, cmd.Wait())}
	}()
	select {
	case result := <-done:
		return result.out, result.err
	case <-ctx.Done():
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err != nil && !errors.Is(err, syscall.ESRCH) {
			return nil, errors.Join(ctx.Err(), fmt.Errorf("kill shell process group: %w", err))
		}
		return nil, ctx.Err()
	}
}
