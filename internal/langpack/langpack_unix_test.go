//go:build darwin || linux

package langpack

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestLoadRejectsFIFO(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "fr.json"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Load(dir, sourceFS(`{}`), "en", nil)
	if err != nil || len(result.Packs) != 0 {
		t.Fatalf("Load = %+v, %v", result, err)
	}
	assertProblems(t, result.Problems, []Problem{{File: "fr.json", Kind: ReadFailed, Detail: "expected a regular file, got p---------"}})
}
