package fsutil

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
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
	if err := os.WriteFile(path, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}

	// Linux POSIX ACL xattr v2: owner, named user, group, mask and other.
	acl := binary.LittleEndian.AppendUint32(nil, 2)
	for _, entry := range []struct {
		tag, perm uint16
		id        uint32
	}{
		{1, 6, ^uint32(0)}, {2, 4, 65534}, {4, 0, ^uint32(0)}, {16, 4, ^uint32(0)}, {32, 0, ^uint32(0)},
	} {
		acl = binary.LittleEndian.AppendUint16(acl, entry.tag)
		acl = binary.LittleEndian.AppendUint16(acl, entry.perm)
		acl = binary.LittleEndian.AppendUint32(acl, entry.id)
	}
	for name, value := range map[string][]byte{
		"system.posix_acl_access": acl,
		"user.huncrow":            []byte("test metadata"),
	} {
		if err := unix.Setxattr(path, name, value, 0); errors.Is(err, unix.EOPNOTSUPP) {
			t.Skipf("%s unsupported: %v", name, err)
		} else if err != nil {
			t.Fatal(err)
		}
	}
	testWriteAtomic(t, path, []byte("new content"), 0o644, rooted)
	assertFile(t, path, "new content", 0o640)
	for name, want := range map[string][]byte{"system.posix_acl_access": acl, "user.huncrow": []byte("test metadata")} {
		got := make([]byte, 128)
		n, err := unix.Getxattr(path, name, got)
		if err != nil || !bytes.Equal(got[:n], want) {
			t.Fatalf("%s after replacing file = %x, %v", name, got, err)
		}
	}
}
