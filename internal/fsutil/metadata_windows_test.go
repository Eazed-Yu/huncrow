package fsutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWriteFileAtomicPreservesACLAndStream(t *testing.T) {
	t.Run("ordinary", func(t *testing.T) { testPreservesACLAndStream(t, false) })
	t.Run("rooted", func(t *testing.T) { testPreservesACLAndStream(t, true) })
}

func testPreservesACLAndStream(t *testing.T, rooted bool) {
	path := filepath.Join(t.TempDir(), "data")
	testWriteAtomic(t, path, []byte("old"), 0o600, rooted)
	const flags = windows.DACL_SECURITY_INFORMATION
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, flags)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 || strings.Contains(sd.String(), ";;;WD)") {
		t.Fatalf("private destination DACL = %s, %v", sd.String(), err)
	}

	stream := path + ":huncrow"
	if err := os.WriteFile(stream, []byte("original stream"), 0o600); err != nil {
		t.Fatal(err)
	}
	testWriteAtomic(t, path, []byte("new content"), 0o644, rooted)
	assertFile(t, path, "new content", 0o600)
	assertFile(t, stream, "original stream", 0o600)
	current, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, flags)
	if err != nil || sd.String() != current.String() {
		t.Fatalf("DACL after replacing file = %v, %v; want %v", current, err, sd)
	}
}
