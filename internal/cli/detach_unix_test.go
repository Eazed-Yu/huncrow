//go:build darwin || linux

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const (
	detachHelperTest = "-test.run=^TestDetachProcessHelper$"
	detachTestEnv    = "HUNCROW_TEST_CLI_DETACH"
	detachTestValue  = "env with spaces"
)

var detachTestArgs = []string{"file with spaces", "--goto", "file.txt:9:2"}

type detachObservation struct {
	Args        []string
	CWD         string
	Marker      string
	Env         string
	Session     bool
	NullStreams bool
}

func TestShouldDetachGates(t *testing.T) {
	if ShouldDetach(func(key string) string {
		if key != detachedEnv {
			t.Errorf("looked up %q, want %q", key, detachedEnv)
		}
		return "1"
	}, false) {
		t.Error("detached child should not detach again")
	}
	if ShouldDetach(func(string) string {
		t.Error("development mode should short-circuit detachment checks")
		return ""
	}, true) {
		t.Error("development mode should not detach")
	}
}

func TestDetachRestart(t *testing.T) {
	wd := t.TempDir()
	gate, err := os.Create(filepath.Join(wd, "gate"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { gate.Close() })
	if err := unix.Flock(int(gate.Fd()), unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], detachHelperTest, "--", "launch")
	cmd.Dir = wd
	cmd.Env = append(cmd.Environ(), detachTestEnv+"="+detachTestValue, detachedEnv+"=previous", "GORACE=atexit_sleep_ms=0")
	cmd.WaitDelay = time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("launcher should exit while the child waits at the gate: %v\n%s", err, out)
	}
	if err := unix.Flock(int(gate.Fd()), unix.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	got := waitForDetachObservation(t, ctx, filepath.Join(wd, "observation"))
	want := detachObservation{
		Args:        detachTestArgs,
		CWD:         wd,
		Marker:      "1",
		Env:         detachTestValue,
		Session:     true,
		NullStreams: true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("detached process = %#v, want %#v", got, want)
	}
}

func TestDetachStartError(t *testing.T) {
	if err := Detach(filepath.Join(t.TempDir(), "missing-executable"), nil); err == nil {
		t.Fatal("Detach swallowed the start error")
	}
}

func TestDetachProcessHelper(t *testing.T) {
	if os.Getenv(detachTestEnv) != detachTestValue {
		return
	}
	args := os.Args[slices.Index(os.Args, "--")+1:]
	if slices.Equal(args, []string{"launch"}) {
		childArgs := append([]string{detachHelperTest, "--"}, detachTestArgs...)
		if err := Detach(os.Args[0], childArgs); err != nil {
			t.Fatal(err)
		}
		return
	}
	gate, err := os.OpenFile("gate", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	if err := unix.Flock(int(gate.Fd()), unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	observation := observeDetachedProcess(t, args)
	data, err := json.Marshal(observation)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("observation.tmp", data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename("observation.tmp", "observation"); err != nil {
		t.Fatal(err)
	}
}

func observeDetachedProcess(t *testing.T, args []string) detachObservation {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	sid, err := unix.Getsid(0)
	if err != nil {
		t.Fatal(err)
	}
	devNull, err := os.Stat(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	nullStreams := true
	for _, stream := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		info, err := stream.Stat()
		if err != nil || !os.SameFile(info, devNull) {
			nullStreams = false
		}
	}
	return detachObservation{
		Args:        args,
		CWD:         wd,
		Marker:      os.Getenv(detachedEnv),
		Env:         os.Getenv(detachTestEnv),
		Session:     sid == os.Getpid(),
		NullStreams: nullStreams,
	}
}

func waitForDetachObservation(t *testing.T, ctx context.Context, path string) detachObservation {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		data, err := os.ReadFile(path)
		if err == nil {
			var observation detachObservation
			if err := json.Unmarshal(data, &observation); err != nil {
				t.Fatal(err)
			}
			return observation
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("detached child did not report an observation: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}
