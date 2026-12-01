//go:build darwin || linux || windows

package document

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/workspace"
)

func TestSaveCoordinatesAcrossProcesses(t *testing.T) {
	t.Run("ordinary", func(t *testing.T) { testSaveCoordinatesAcrossProcesses(t, false) })
	t.Run("workspace", func(t *testing.T) { testSaveCoordinatesAcrossProcesses(t, true) })
}

func testSaveCoordinatesAcrossProcesses(t *testing.T, scoped bool) {
	path := writeFixture(t, "shared.txt", "original")
	expected := fixtureStamp(t, path)
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	unlock, err := lockSaveDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if unlock != nil {
			if err := unlock(); err != nil {
				t.Error(err)
			}
		}
	}()
	child, input, output, stderr := startSaveHelper(t, path, scoped)
	if !output.Scan() || output.Text() != "ready" {
		t.Fatalf("helper did not load the shared stamp: %q, %v", output.Text(), output.Err())
	}
	if err := input.Close(); err != nil { // EOF starts the helper's save.
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- child.Wait() }()
	select {
	case err := <-result:
		t.Fatalf("helper completed with directory still locked: %v, %s", err, stderr)
	case <-time.After(200 * time.Millisecond):
	}
	err = unlock()
	unlock = nil
	if err != nil {
		t.Fatal(err)
	}
	_, parentErr := Save(path, "parent", UTF8, LF, expected, SaveOptions{})
	childErr := <-result
	var exit *exec.ExitError
	switch {
	case parentErr == nil && errors.As(childErr, &exit) && exit.ExitCode() == 2:
		assertContents(t, path, "parent")
	case errors.Is(parentErr, ErrConflict) && childErr == nil:
		assertContents(t, path, "child")
	default:
		t.Fatalf("expected one writer and one conflict, parent: %v, child: %v %s", parentErr, childErr, stderr)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("entries after save: %v, %v", entries, err)
	}
}

func startSaveHelper(t *testing.T, path string, scoped bool) (*exec.Cmd, io.WriteCloser, *bufio.Scanner, *bytes.Buffer) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSaveProcessHelper$")
	cmd.Env = append(os.Environ(), "HUNCROW_TEST_SAVE_PATH="+path, "GORACE=atexit_sleep_ms=0")
	if scoped {
		cmd.Env = append(cmd.Env, "HUNCROW_TEST_SAVE_SCOPED=1")
	}
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	})
	return cmd, input, bufio.NewScanner(output), &stderr
}

func TestSaveProcessHelper(t *testing.T) {
	path := os.Getenv("HUNCROW_TEST_SAVE_PATH")
	if path == "" {
		return
	}
	file := File{Path: path}
	if os.Getenv("HUNCROW_TEST_SAVE_SCOPED") == "1" {
		ws, err := workspace.Open(filepath.Dir(path), workspace.Options{})
		if err != nil {
			t.Fatal(err)
		}
		file = File{Path: filepath.Base(path), Workspace: ws}
	}
	doc, err := file.Load(LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("ready")
	if bufio.NewScanner(os.Stdin).Scan() {
		t.Fatal("expected EOF to start save")
	}
	_, err = file.Save("child", doc.Encoding, doc.EOL, doc.Stamp, SaveOptions{})
	if errors.Is(err, ErrConflict) {
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}
