package shellenv

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestParseEnv0(t *testing.T) {
	const marker = "HUNCROW_TEST_MARKER"
	out := []byte("startup chatter\nBEFORE=ignored\x00\n" + marker + "\n" +
		"PATH=/test/bin\x00VALUE=a=b\nsecond line\x00EMPTY=\x00malformed\x00" +
		"SHLVL=1\x00_=/usr/bin/env\x00PWD=/test\x00OLDPWD=/\x00")
	want := []string{"PATH=/test/bin", "VALUE=a=b\nsecond line", "EMPTY="}
	if got := ParseEnv0(out, marker); !slices.Equal(got, want) {
		t.Errorf("ParseEnv0 = %q, want %q", got, want)
	}
	for _, out := range [][]byte{nil, []byte("PATH=/test/bin\x00"), []byte(marker + "\n")} {
		if got := ParseEnv0(out, marker); got != nil {
			t.Errorf("ParseEnv0(%q) = %q, want nil", out, got)
		}
	}
}

func TestLookPath(t *testing.T) {
	processDir, providedDir := t.TempDir(), t.TempDir()
	t.Setenv("PATH", processDir)
	writeExecutable(t, processDir, "process-only.exe")
	target := writeExecutable(t, providedDir, "target.exe")
	if err := os.Mkdir(filepath.Join(processDir, "target.exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + processDir + string(os.PathListSeparator) + providedDir, "PATHEXT=.EXE"}
	if got, err := LookPath(env, "target.exe"); got != target || err != nil {
		t.Fatalf("LookPath = (%q, %v), want (%q, nil)", got, err, target)
	}
	if _, err := LookPath([]string{"PATH=" + providedDir, "PATHEXT=.EXE"}, "process-only.exe"); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("LookPath = %v, want exec.ErrNotFound", err)
	}
	if _, err := LookPath(nil, "process-only.exe"); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("LookPath without PATH = %v, want exec.ErrNotFound", err)
	}
}

func writeExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}
