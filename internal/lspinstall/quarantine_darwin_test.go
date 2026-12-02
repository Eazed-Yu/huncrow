package lspinstall

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestRemoveQuarantine(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "server")
	if err := os.WriteFile(file, nil, 0755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{root, file} {
		if err := unix.Setxattr(path, quarantineAttribute, []byte("0081;63935700;Huncrow;"), 0); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := removeQuarantine(root); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{root, file} {
		if _, err := unix.Getxattr(path, quarantineAttribute, nil); !errors.Is(err, unix.ENOATTR) {
			t.Errorf("quarantine on %s: %v, want ENOATTR", path, err)
		}
	}
}
