package agents

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const (
	serviceInitMarkerEnv = "HUNCROW_SERVICE_TEST_INIT_MARKER"
	serviceInitGateEnv   = "HUNCROW_SERVICE_TEST_INIT_GATE"
)

func init() { serviceFakeScenarios["startup-gate"] = fakeServiceStartupGate }

func fakeServiceStartupGate(w *serviceFakeWire) error {
	id, err := w.request("initialize", nil)
	if err != nil {
		return err
	}
	if err := os.WriteFile(os.Getenv(serviceInitMarkerEnv), nil, 0o600); err != nil {
		return err
	}
	gate := os.Getenv(serviceInitGateEnv)
	for {
		if _, err := os.Stat(gate); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		time.Sleep(time.Millisecond)
	}
	if err := w.reply(id, map[string]any{"protocolVersion": 1}); err != nil {
		return err
	}
	id, err = w.request("session/new", nil)
	if err != nil {
		return err
	}
	if err := w.reply(id, map[string]any{"sessionId": "started"}); err != nil {
		return err
	}
	return w.expectClose()
}

type serviceStartupFixture struct {
	service *Service
	agent   Agent
	ws      Workspace
	marker  string
	gate    string
}

func newServiceStartupFixture(t *testing.T) serviceStartupFixture {
	t.Helper()
	dir := t.TempDir()
	f := serviceStartupFixture{
		service: newTestService(t, nil), agent: serviceFakeAgent(t, "startup-gate"), ws: Workspace{Root: dir},
		marker: filepath.Join(dir, "started"), gate: filepath.Join(dir, "continue"),
	}
	f.agent.Launch.Env = append(f.agent.Launch.Env, serviceInitMarkerEnv+"="+f.marker, serviceInitGateEnv+"="+f.gate)
	return f
}

func (f serviceStartupFixture) open(ctx context.Context) <-chan error {
	result := make(chan error, 1)
	go func() {
		chat, err := f.service.Open(ctx, f.agent, f.ws)
		if err == nil && chat.SessionID != "started" {
			err = fmt.Errorf("opened unexpected session %q", chat.SessionID)
		}
		result <- err
	}()
	return result
}

func (f serviceStartupFixture) waitForWaiters(t *testing.T, ctx context.Context, count int) *serviceConn {
	t.Helper()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		_, markerErr := os.Stat(f.marker)
		if markerErr != nil && !errors.Is(markerErr, os.ErrNotExist) {
			t.Fatal(markerErr)
		}
		f.service.mu.Lock()
		conn := f.service.connections[f.agent.ID]
		waiting := conn != nil && conn.waiters == count
		f.service.mu.Unlock()
		if markerErr == nil && waiting {
			return conn
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for %d initialize waiters: %v", count, ctx.Err())
		case <-ticker.C:
		}
	}
}

func waitServiceOpen(t *testing.T, ctx context.Context, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		t.Fatalf("waiting for Open: %v", ctx.Err())
		return nil
	}
}

func TestServiceStartupWaitersCancelIndependently(t *testing.T) {
	ctx := newServiceTestContext(t)
	fixture := newServiceStartupFixture(t)
	firstCtx, cancelFirst := context.WithCancel(ctx)
	defer cancelFirst()
	first := fixture.open(firstCtx)
	conn := fixture.waitForWaiters(t, ctx, 1)
	second := fixture.open(ctx)
	if got := fixture.waitForWaiters(t, ctx, 2); got != conn {
		t.Fatal("second Open did not wait on the first connection")
	}
	cancelFirst()
	if err := waitServiceOpen(t, ctx, first); !errors.Is(err, context.Canceled) {
		t.Fatalf("first Open = %v, want context cancellation", err)
	}
	if err := os.WriteFile(fixture.gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := waitServiceOpen(t, ctx, second); err != nil {
		t.Fatalf("second Open failed after first caller cancelled: %v", err)
	}
}

func TestServiceReapsStalledInitialization(t *testing.T) {
	for _, shutdown := range []bool{false, true} {
		name := "last caller cancelled"
		if shutdown {
			name = "service shutdown"
		}
		t.Run(name, func(t *testing.T) {
			ctx := newServiceTestContext(t)
			fixture := newServiceStartupFixture(t)
			caller, cancel := context.WithCancel(ctx)
			defer cancel()
			result := fixture.open(caller)
			conn := fixture.waitForWaiters(t, ctx, 1)
			if shutdown {
				fixture.service.Shutdown()
			} else {
				cancel()
			}
			if err := waitServiceOpen(t, ctx, result); err == nil || (!shutdown && !errors.Is(err, context.Canceled)) {
				t.Fatalf("stalled Open returned %v", err)
			}
			select {
			case <-conn.done:
			case <-ctx.Done():
				t.Fatal("stalled ACP process was left running")
			}
		})
	}
}
