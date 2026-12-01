package recovery

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsRecoveryRestoresWithoutReplacingNewFile(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	path := t.TempDir()
	name := "test.txt"
	original := filepath.Join(path, name)
	if err := os.WriteFile(original, []byte("recover this"), 0o600); err != nil {
		t.Fatal(err)
	}
	quarantineTestEntry(t, path, name)
	items, err := List(path)
	if err != nil || len(items) != 1 || items[0].Path != original {
		t.Fatalf("reopened recovery items = %+v, %v", items, err)
	}
	item := items[0]
	if _, err := os.Stat(original); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("original after quarantine: %v", err)
	}
	if err := os.WriteFile(original, []byte("new edit"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Restore(path, item.ID); err == nil || !strings.Contains(err.Error(), item.Payload) {
		t.Fatalf("restore conflict = %v", err)
	}
	wantRecoveryContents(t, original, "new edit")
	wantRecoveryContents(t, item.Payload, "recover this")
	if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}
	if err := Restore(path, item.ID); err != nil {
		t.Fatal(err)
	}
	wantRecoveryContents(t, original, "recover this")
	if items, err := List(path); err != nil || len(items) != 0 {
		t.Fatalf("recovery after restore = %+v, %v", items, err)
	}
}

func TestWindowsRecoveryRetainsPayloadWhenParentIsReplaced(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	path := t.TempDir()
	parent := filepath.Join(path, "parent")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join("parent", "test.txt")
	if err := os.WriteFile(filepath.Join(path, name), []byte("recover this"), 0o600); err != nil {
		t.Fatal(err)
	}
	item := quarantineTestEntry(t, path, name)
	if err := os.Rename(parent, filepath.Join(path, "old-parent")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Restore(path, item.ID); err == nil || !strings.Contains(err.Error(), item.Payload) {
		t.Fatalf("restore after parent replacement = %v", err)
	}
	wantRecoveryContents(t, item.Payload, "recover this")
	if _, err := os.Stat(filepath.Join(path, name)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("replacement directory was modified: %v", err)
	}
}

func quarantineTestEntry(t *testing.T, path, name string) Item {
	t.Helper()
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil {
		t.Fatal(err)
	}
	item, err := Quarantine(root, name, info)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func wantRecoveryContents(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("contents of %s = %q, %v", path, got, err)
	}
}
