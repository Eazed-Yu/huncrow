package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func init() {
	fakeAgentModes["transport-incompatible"] = fakeUnsupportedAgent
	fakeAgentModes["transport-crash"] = fakeCrashAgent
	fakeAgentModes["transport-block-writer"] = fakeBlockedWriterAgent
	fakeAgentModes["transport-final-reply"] = fakeFinalReplyAgent
	fakeAgentModes["transport-cancel-call"] = fakeCancellingAgent
	fakeAgentInitialize["transport-incompatible"] = json.RawMessage(`{"protocolVersion":2}`)
}

func TestStartInitializeAndReplyBeforeEOF(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	startCtx, cancelStart := context.WithCancel(ctx)
	defer cancelStart()
	conn := startTransportAgent(t, startCtx, fakeSpec(t, "transport-final-reply"))
	if got := conn.Agent(); got.ProtocolVersion != 1 || got.AgentInfo == nil || got.AgentInfo.Name != "fake-agent" {
		t.Fatalf("Agent() = %+v", got)
	}
	// Cancelling the launch context after handshake must not affect later RPCs.
	cancelStart()
	var got string
	if err := conn.call(ctx, "test/final", nil, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 128<<10 || !strings.HasSuffix(got, "界") {
		t.Fatalf("unexpected final reply length %d", len(got))
	}
	waitTransportDone(t, ctx, conn)
}

func TestStartUnsupportedVersionReapsProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	spec := fakeSpec(t, "transport-incompatible")
	conn, err := Start(ctx, spec, ClientInfo{Name: "test-client", Version: "1"}, nil)
	if conn != nil || !errors.Is(err, ErrUnsupportedVersion) {
		t.Fatalf("Start() = (%v, %v), want ErrUnsupportedVersion", conn, err)
	}
	data, err := os.ReadFile(filepath.Join(spec.Dir, "stopped.pid"))
	if err != nil {
		t.Fatalf("agent did not observe stdin EOF: %v", err)
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil {
		t.Fatal(err)
	}
	// Windows does not support probing a process with signal zero.
	if runtime.GOOS != "windows" {
		process, err := os.FindProcess(pid)
		if err != nil {
			t.Fatal(err)
		}
		defer process.Release()
		if err := process.Signal(syscall.Signal(0)); err == nil {
			t.Fatalf("incompatible agent process %d is still alive", pid)
		}
	}
}

func TestAgentCrashKeepsStderrTail(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn := startTransportAgent(t, ctx, fakeSpec(t, "transport-crash"))
	err := conn.call(ctx, "test/crash", nil, nil)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || !strings.Contains(err.Error(), "fake agent stderr tail") || strings.Contains(err.Error(), "truncated stderr prefix") {
		t.Fatalf("unexpected crash: %v", err)
	}
	waitTransportDone(t, ctx, conn)
	if conn.Err() != err {
		t.Fatalf("Conn.Err() = %v, pending request error = %v", conn.Err(), err)
	}
	checkConcurrentClose(t, conn)
}

func TestCallContextCancelsWithoutMisroutingLateResponse(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	spec := fakeSpec(t, "transport-cancel-call")
	conn := startTransportAgent(t, ctx, spec)
	requestCtx, cancelRequest := context.WithCancel(ctx)
	defer cancelRequest()
	first := make(chan error, 1)
	go func() { first <- conn.call(requestCtx, "test/first", nil, nil) }()
	waitAgentMarker(t, ctx, spec, "received")
	cancelRequest()
	checkTransportError(t, ctx, first, context.Canceled)

	var got string
	if err := conn.call(ctx, "test/second", nil, &got); err != nil || got != "second" {
		t.Fatalf("second call = (%q, %v)", got, err)
	}
}

func TestCallContextCancelsUnderWriterBackpressure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	spec := fakeSpec(t, "transport-block-writer")
	conn := startTransportAgent(t, ctx, spec)
	requestCtx, cancelRequest := context.WithCancel(ctx)
	defer cancelRequest()
	blocked := make(chan error, 1)
	go func() {
		blocked <- conn.call(requestCtx, "test/large", strings.Repeat("x", 8<<20), nil)
	}()
	waitAgentMarker(t, ctx, spec, "blocked")
	cancelRequest()
	checkTransportError(t, ctx, blocked, context.Canceled)

	queuedCtx, cancelQueued := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancelQueued()
	if err := conn.call(queuedCtx, "test/queued", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("queued call = %v, want context.DeadlineExceeded", err)
	}
	closed := make(chan error, 1)
	go func() { closed <- conn.Close() }()
	checkTransportError(t, ctx, closed, nil)
	waitTransportDone(t, ctx, conn)
	if err := conn.Err(); !errors.Is(err, ErrClosed) || !strings.Contains(err.Error(), "blocked agent stderr") {
		t.Fatalf("Conn.Err() = %v, want ErrClosed with stderr tail", err)
	}
	checkConcurrentClose(t, conn)
}

func fakeFinalReplyAgent(w *testWire) error {
	msg, err := w.receive()
	if err != nil {
		return err
	}
	result := strings.Repeat("x", (128<<10)-len("界")) + "界"
	return w.send(testMessage{ID: msg.ID, Result: testJSON(result)})
}

func fakeUnsupportedAgent(w *testWire) error {
	if _, err := w.receive(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("expected stdin EOF after version rejection, got %v", err)
	}
	return os.WriteFile("stopped.pid", []byte(strconv.Itoa(os.Getpid())), 0600)
}

func fakeCrashAgent(w *testWire) error {
	if _, err := w.receive(); err != nil {
		return err
	}
	if _, err := fmt.Fprint(os.Stderr, "truncated stderr prefix", strings.Repeat("x", 12<<10)); err != nil {
		return err
	}
	return errors.New("fake agent stderr tail")
}

func fakeCancellingAgent(w *testWire) error {
	first, err := w.receive()
	if err != nil {
		return err
	}
	if err := os.WriteFile("received", nil, 0600); err != nil {
		return err
	}
	second, err := w.receive()
	if err != nil {
		return err
	}
	if err := w.send(testMessage{ID: first.ID, Result: testJSON("late first")}); err != nil {
		return err
	}
	return w.send(testMessage{ID: second.ID, Result: testJSON("second")})
}

func fakeBlockedWriterAgent(w *testWire) error {
	if _, err := w.reader.ReadByte(); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(os.Stderr, "blocked agent stderr"); err != nil {
		return err
	}
	if err := os.WriteFile("blocked", nil, 0600); err != nil {
		return err
	}
	time.Sleep(time.Minute)
	return errors.New("blocked agent was not stopped")
}

func startTransportAgent(t *testing.T, ctx context.Context, spec LaunchSpec) *Conn {
	t.Helper()
	conn, err := Start(ctx, spec, ClientInfo{Name: "test-client", Version: "1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	return conn
}

func waitTransportDone(t *testing.T, ctx context.Context, conn *Conn) {
	t.Helper()
	select {
	case <-conn.Done():
	case <-ctx.Done():
		t.Fatalf("connection did not close: %v", ctx.Err())
	}
}

func waitAgentMarker(t *testing.T, ctx context.Context, spec LaunchSpec, name string) {
	t.Helper()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(filepath.Join(spec.Dir, name)); !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				t.Fatal(err)
			}
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("agent did not create %s: %v", name, ctx.Err())
		}
	}
}

func checkTransportError(t *testing.T, ctx context.Context, got <-chan error, want error) {
	t.Helper()
	select {
	case err := <-got:
		if !errors.Is(err, want) {
			t.Fatalf("operation returned %v, want %v", err, want)
		}
	case <-ctx.Done():
		t.Fatalf("operation did not return: %v", ctx.Err())
	}
}

func checkConcurrentClose(t *testing.T, conn *Conn) {
	t.Helper()
	var closes sync.WaitGroup
	for range 4 {
		closes.Go(func() {
			if err := conn.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	closes.Wait()
}
