//go:build darwin || linux

package shellenv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const helperMode = "HUNCROW_TEST_LOGIN_SHELL"

func TestMain(m *testing.M) {
	mode := os.Getenv(helperMode)
	if mode == "" {
		os.Exit(m.Run())
	}
	if err := runShellHelper(mode); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func runShellHelper(mode string) error {
	switch mode {
	case "spawn":
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), helperMode+"=hold")
		child.Stdout = os.Stdout
		return child.Start()
	case "hold":
		return holdShellLock(os.Getenv("HUNCROW_TEST_SHELL_LOCK"))
	case "sleep":
		time.Sleep(time.Minute)
		return nil
	case "output", "only-filtered":
		return printShellEnv(mode)
	case "no-marker":
		_, err := fmt.Fprint(os.Stdout, "startup chatter\nBEFORE=ignored\x00")
		return err
	default:
		return fmt.Errorf("unexpected login shell helper mode %q", mode)
	}
}

func printShellEnv(mode string) error {
	if len(os.Args) != 5 || !slices.Equal(os.Args[1:4], []string{"-l", "-i", "-c"}) {
		return errors.New("expected login and interactive flags")
	}
	stdin, err := io.ReadAll(os.Stdin)
	if err != nil || len(stdin) != 0 {
		return fmt.Errorf("expected empty stdin, got %d bytes and %v", len(stdin), err)
	}
	command := strings.Split(os.Args[4], "'")
	if len(command) != 5 || !strings.HasSuffix(command[4], "env -0") {
		return errors.New("expected shell command to print a marker then run env -0")
	}
	payload := "SHLVL=1\x00PWD=/test\x00_=/usr/bin/env\x00"
	if mode == "output" {
		payload += "PATH=/test/bin\x00VALUE=a=b\nline\x00"
	}
	_, err = fmt.Fprintf(os.Stdout, "startup chatter\nBEFORE=ignored\x00\n%s\n%s", command[3], payload)
	return err
}

func holdShellLock(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	if _, err := fmt.Fprint(file, os.Getpid()); err != nil {
		return err
	}
	time.Sleep(time.Minute)
	return nil
}

func setShellHelper(t *testing.T, mode string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", executable)
	t.Setenv(helperMode, mode)
	t.Setenv("GORACE", "atexit_sleep_ms=0")
}

func TestResolve(t *testing.T) {
	setShellHelper(t, "output")
	want := []string{"PATH=/test/bin", "VALUE=a=b\nline"}
	if got, err := Resolve(t.Context(), 2*time.Second); err != nil || !slices.Equal(got, want) {
		t.Fatalf("Resolve = (%q, %v), want (%q, nil)", got, err, want)
	}
}

func TestResolveEmptyEnvironment(t *testing.T) {
	setShellHelper(t, "only-filtered")
	if got, err := Resolve(t.Context(), 2*time.Second); err != nil || len(got) != 0 {
		t.Fatalf("Resolve = (%q, %v), want an empty environment and nil error", got, err)
	}
}

func TestResolveMissingMarker(t *testing.T) {
	setShellHelper(t, "no-marker")
	if got, err := Resolve(t.Context(), 2*time.Second); got != nil || err == nil || !strings.Contains(err.Error(), "did not emit the environment marker") {
		t.Fatalf("Resolve = (%q, %v), want nil environment and a missing marker error", got, err)
	}
}

func TestResolveConfiguredShellError(t *testing.T) {
	t.Setenv("SHELL", filepath.Join(t.TempDir(), "missing-shell"))
	if _, err := Resolve(t.Context(), time.Second); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Resolve = %v, want os.ErrNotExist", err)
	}
}

func TestResolveTimeout(t *testing.T) {
	setShellHelper(t, "sleep")
	checkResolveTimeout(t, 100*time.Millisecond)
}

func TestResolveTimeoutWithInheritedStdout(t *testing.T) {
	setShellHelper(t, "spawn")
	path := filepath.Join(t.TempDir(), "child.lock")
	t.Setenv("HUNCROW_TEST_SHELL_LOCK", path)
	checkResolveTimeout(t, 500*time.Millisecond)
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("descendant failed to start: %v", err)
	}
	defer file.Close()
	pidText, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(pidText))
	if err != nil {
		t.Fatalf("missing descendant PID: %v", err)
	}
	deadline := time.Now().Add(250 * time.Millisecond)
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("descendant still holds its lock: %v", err)
		}
		time.Sleep(time.Millisecond)
	}
}

func checkResolveTimeout(t *testing.T, timeout time.Duration) {
	t.Helper()
	start := time.Now()
	if got, err := Resolve(t.Context(), timeout); got != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Resolve = (%q, %v), want (nil, context.DeadlineExceeded)", got, err)
	}
	if elapsed := time.Since(start); elapsed < timeout-20*time.Millisecond || elapsed > timeout+time.Second {
		t.Fatalf("Resolve returned after %s with timeout %s", elapsed, timeout)
	}
}

func TestResolverFallback(t *testing.T) {
	setShellHelper(t, "sleep")
	t.Setenv("HUNCROW_TEST_FALLBACK", "present")
	const timeout = 100 * time.Millisecond
	r := Start(t.Context(), timeout)
	started := time.Now()
	got := r.Env()
	if !slices.Contains(got, "HUNCROW_TEST_FALLBACK=present") || time.Since(started) > timeout+time.Second {
		t.Fatal("Env did not return the process environment within the timeout")
	}
	select {
	case <-r.done:
	case <-time.After(time.Second):
		t.Fatal("background resolution did not finish after timeout")
	}
	if !r.Ready() {
		t.Fatal("Ready did not report completed resolution")
	}
	if err := r.Err(); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Err = %v, want context.DeadlineExceeded", err)
	}
	got[slices.Index(got, "HUNCROW_TEST_FALLBACK=present")] = "changed"
	if !slices.Contains(r.Env(), "HUNCROW_TEST_FALLBACK=present") {
		t.Fatal("mutating the fallback changed a subsequent result")
	}
}

func TestResolverConcurrentEnv(t *testing.T) {
	setShellHelper(t, "output")
	r := Start(t.Context(), 2*time.Second)
	var readers sync.WaitGroup
	for range 16 {
		readers.Go(func() {
			_ = r.Ready()
			_ = r.Err()
			got := r.Env()
			if !slices.Equal(got, []string{"PATH=/test/bin", "VALUE=a=b\nline"}) {
				t.Errorf("Env = %q, want the shell environment", got)
				return
			}
			got[0] = "changed"
		})
	}
	readers.Wait()
	if !r.Ready() || r.Err() != nil {
		t.Fatalf("Ready = %v, Err = %v", r.Ready(), r.Err())
	}
	if got := r.Env(); !slices.Contains(got, "PATH=/test/bin") {
		t.Fatalf("mutating a result changed the cached environment: %q", got)
	}
}

func TestLookPathSkipsNonexecutables(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "target"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LookPath([]string{"PATH=" + dir}, "target"); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("LookPath = %v, want exec.ErrNotFound", err)
	}
}

func TestLookPathChecksCurrentUserExecutePermission(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can execute files with any execute bit set")
	}
	first, second := t.TempDir(), t.TempDir()
	blocked := writeExecutable(t, first, "target")
	if err := os.Chmod(blocked, 0o001); err != nil {
		t.Fatal(err)
	}
	want := writeExecutable(t, second, "target")
	env := []string{"PATH=" + first + string(os.PathListSeparator) + second}
	if got, err := LookPath(env, "target"); err != nil || got != want {
		t.Fatalf("LookPath = (%q, %v), want (%q, nil)", got, err, want)
	}
}
