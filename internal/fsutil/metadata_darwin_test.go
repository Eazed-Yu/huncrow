package fsutil

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestWriteFileAtomicPreservesACLAndXattr(t *testing.T) {
	t.Run("ordinary", func(t *testing.T) { testPreservesACLAndXattr(t, false) })
	t.Run("rooted", func(t *testing.T) { testPreservesACLAndXattr(t, true) })
}

func testPreservesACLAndXattr(t *testing.T, rooted bool) {
	path := filepath.Join(t.TempDir(), "data")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	const rule = "everyone deny execute"
	if out, err := exec.Command("/bin/chmod", "+a", rule, path).CombinedOutput(); err != nil {
		t.Fatalf("set ACL: %v: %s", err, out)
	}
	const name = "org.huncrow.test"
	value := []byte("original attribute")
	if err := unix.Setxattr(path, name, value, 0); err != nil {
		t.Fatal(err)
	}
	testWriteAtomic(t, path, []byte("new content"), 0o644, rooted)
	assertFile(t, path, "new content", 0o600)
	out, err := exec.Command("/bin/ls", "-le", path).CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte(rule)) {
		t.Fatalf("ACL after replacing file: %v: %s", err, out)
	}
	got := make([]byte, 64)
	n, err := unix.Getxattr(path, name, got)
	if err != nil || !bytes.Equal(got[:n], value) {
		t.Fatalf("xattr after replacing file = %q, %v", got, err)
	}
}
