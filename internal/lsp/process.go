package lsp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

type serverProcess struct {
	cmd        *exec.Cmd
	in         *os.File
	out        *os.File
	stderr     *os.File
	stderrDone chan struct{}
	exited     context.Context
	waitError  error
}

type logWriter struct{ manager *Manager }

func (w logWriter) Write(data []byte) (int, error) { return w.manager.writeLog(data) }

func startProcess(m *Manager, s *server, dir, executable string) (*serverProcess, error) {
	// Use parent-owned pipes so Wait can detect a crash without closing stdout
	// ahead of the RPC reader. A descendant retaining stdout cannot delay Wait.
	var pipes [3][2]*os.File
	for i := range pipes {
		read, write, err := os.Pipe()
		if err != nil {
			closePipes(pipes[:i])
			return nil, err
		}
		pipes[i] = [2]*os.File{read, write}
	}
	cmd := exec.Command(executable, s.spec.Command[1:]...)
	cmd.Dir, cmd.Env = dir, s.env
	hideConsole(cmd)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = pipes[0][0], pipes[1][1], pipes[2][1]
	if err := cmd.Start(); err != nil {
		closePipes(pipes[:])
		return nil, err
	}
	_ = pipes[0][0].Close()
	_ = pipes[1][1].Close()
	_ = pipes[2][1].Close()

	exited, signalExit := context.WithCancel(context.Background())
	p := &serverProcess{cmd: cmd, in: pipes[0][1], out: pipes[1][0], stderr: pipes[2][0], stderrDone: make(chan struct{}), exited: exited}
	go func() {
		p.waitError = cmd.Wait()
		signalExit()
	}()
	go func() {
		defer close(p.stderrDone)
		_, err := io.Copy(logWriter{m}, p.stderr)
		if err != nil && !errors.Is(err, os.ErrClosed) {
			m.report(fmt.Errorf("lsp: read server stderr: %w", err))
		}
	}()
	return p, nil
}

func closePipes(pipes [][2]*os.File) {
	for _, pipe := range pipes {
		_ = pipe[0].Close()
		_ = pipe[1].Close()
	}
}

func (p *serverProcess) close(ctx context.Context) {
	if p.exited.Err() == nil {
		_ = p.cmd.Process.Kill()
	}
	<-p.exited.Done()
	_ = p.in.Close()
	_ = p.out.Close()
	// Give the logger time to drain bytes already in the pipe. A descendant
	// retaining stderr or a blocked log writer cannot delay process cleanup.
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-p.stderrDone:
	case <-ctx.Done():
	case <-timer.C:
	}
	_ = p.stderr.Close()
}

func (p *serverProcess) crashError() error {
	if p.waitError != nil {
		return p.waitError
	}
	return errors.New("lsp: server exited unexpectedly")
}

func (p *serverProcess) shutdown(ctx context.Context, rpc *rpcClient) error {
	shutdownErr := rpc.call(ctx, "shutdown", nil, nil)
	exitErr := rpc.notify("exit", nil)
	select {
	case <-p.exited.Done():
		return errors.Join(shutdownErr, exitErr, p.waitError)
	case <-ctx.Done():
		return ctx.Err()
	}
}
