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
	original, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, flags)
	if err != nil {
		t.Fatal(err)
	}
	originalControl, _, err := original.Control()
	if err != nil {
		t.Fatal(err)
	}
	originalSDDL := original.String()
	_, originalACEs, hasACEs := strings.Cut(originalSDDL, "(")
	const privateDACL = windows.SE_DACL_PRESENT | windows.SE_DACL_PROTECTED
	if originalControl&privateDACL != privateDACL || !hasACEs || strings.Contains(originalACEs, ";;;WD)") {
		t.Fatalf("private destination DACL = %q (control %#x)", originalSDDL, originalControl)
	}

	stream := path + ":huncrow"
	if err := os.WriteFile(stream, []byte("original stream"), 0o600); err != nil {
		t.Fatal(err)
	}
	testWriteAtomic(t, path, []byte("new content"), 0o644, rooted)
	assertFile(t, path, "new content", 0o600)
	assertFile(t, stream, "original stream", 0o600)
	current, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, flags)
	if err != nil {
		t.Fatal(err)
	}
	currentControl, _, err := current.Control()
	if err != nil {
		t.Fatal(err)
	}
	currentSDDL := current.String()
	_, currentACEs, hasACEs := strings.Cut(currentSDDL, "(")
	// SetSecurityInfo can add SE_DACL_AUTO_INHERITED when applying the inheritance model.
	// https://learn.microsoft.com/en-us/windows/win32/secauthz/automatic-propagation-of-inheritable-aces
	if !hasACEs || currentACEs != originalACEs ||
		(currentControl != originalControl && currentControl != originalControl|windows.SE_DACL_AUTO_INHERITED) {
		t.Fatalf("DACL after replacing file = %q (control %#x), want %q (control %#x with optional AI addition)",
			currentSDDL, currentControl, originalSDDL, originalControl)
	}
}
