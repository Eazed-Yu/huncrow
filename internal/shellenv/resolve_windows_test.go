//go:build windows

package shellenv

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"
)

func TestLookPathPATHEXT(t *testing.T) {
	dir := t.TempDir()
	want := writeExecutable(t, dir, "target.test")
	writeExecutable(t, dir, "target.exe")
	t.Setenv("PATHEXT", ".EXE")
	env := []string{"pAtH=" + dir, "PathExt=TEST;.EXE"}
	if got, err := LookPath(env, "target"); got != want || err != nil {
		t.Fatalf("LookPath = (%q, %v), want (%q, nil)", got, err, want)
	}
	if _, err := LookPath([]string{"PATH=" + dir, "PATHEXT=.CMD"}, "target"); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("LookPath = %v, want exec.ErrNotFound", err)
	}
}

func TestResolveWindows(t *testing.T) {
	t.Setenv("SHELL", "missing-shell")
	want := os.Environ()
	got, err := Resolve(t.Context(), time.Second)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("Resolve returned %d entries and %v, want %d process entries", len(got), err, len(want))
	}
}
