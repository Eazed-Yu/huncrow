package lsp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type serverProcess struct {
	cmd        *exec.Cmd
	in         *os.File
	out        *os.File
	stderr     *os.File
	stderrDone chan struct{}
	stderrErr  error
	tail       stderrTail
	exited     context.Context
	waitError  error
	terminate  func() error
}

type logWriter struct{ manager *Manager }

func (w logWriter) Write(data []byte) (int, error) { return w.manager.writeLog(data) }

func startProcess(cmd *exec.Cmd, m *Manager) (*serverProcess, error) {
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
	cmd.Stdin, cmd.Stdout, cmd.Stderr = pipes[0][0], pipes[1][1], pipes[2][1]
	killGroup, err := startProcessGroup(cmd)
	if err != nil {
		closePipes(pipes[:])
		return nil, err
	}
	_ = pipes[0][0].Close()
	_ = pipes[1][1].Close()
	_ = pipes[2][1].Close()

	exited, signalExit := context.WithCancel(context.Background())
	p := &serverProcess{cmd: cmd, in: pipes[0][1], out: pipes[1][0], stderr: pipes[2][0], stderrDone: make(chan struct{}), exited: exited}
	p.terminate = sync.OnceValue(func() error {
		if err := killGroup(); err != nil {
			// Still reap the group leader if the OS denied group cleanup.
			killErr := cmd.Process.Kill()
			if errors.Is(killErr, os.ErrProcessDone) {
				killErr = nil
			}
			return errors.Join(fmt.Errorf("lsp: terminate server process group: %w", err), killErr)
		}
		return nil
	})
	go func() {
		p.waitError = cmd.Wait()
		// Release any pipe handles inherited by descendants before signaling exit.
		p.terminate()
		signalExit()
	}()
	go p.readStderr(m)
	return p, nil
}

const stderrTailSize = 4 << 10

type stderrTail struct {
	mu   sync.Mutex
	data []byte
}

func (t *stderrTail) Write(data []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(data) >= stderrTailSize {
		t.data = append(t.data[:0], data[len(data)-stderrTailSize:]...)
	} else {
		if excess := len(t.data) + len(data) - stderrTailSize; excess > 0 {
			t.data = t.data[:copy(t.data, t.data[excess:])]
		}
		t.data = append(t.data, data...)
	}
	return len(data), nil
}

func (t *stderrTail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.data))
}

func (p *serverProcess) readStderr(m *Manager) {
	defer close(p.stderrDone)
	var writer io.Writer = &p.tail
	if m != nil {
		writer = io.MultiWriter(writer, logWriter{m})
	}
	if _, err := io.Copy(writer, p.stderr); err != nil && !errors.Is(err, os.ErrClosed) {
		p.stderrErr = fmt.Errorf("lsp: read server stderr: %w", err)
		if m != nil {
			m.report(p.stderrErr)
		}
	}
}

func closePipes(pipes [][2]*os.File) {
	for _, pipe := range pipes {
		_ = pipe[0].Close()
		_ = pipe[1].Close()
	}
}

func (p *serverProcess) close(ctx context.Context) error {
	err := p.terminate()
	<-p.exited.Done()
	_ = p.in.Close()
	_ = p.out.Close()
	// Give the logger time to drain buffered stderr without waiting forever
	// on an external log writer.
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-p.stderrDone:
	case <-ctx.Done():
	case <-timer.C:
	}
	_ = p.stderr.Close()
	return err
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
