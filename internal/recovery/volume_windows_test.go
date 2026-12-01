package recovery

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsRecoveryOutsideLocalAppDataVolume(t *testing.T) {
	base := os.Getenv("HUNCROW_RECOVERY_TEST_SECOND_VOLUME")
	if base == "" {
		t.Skip("set HUNCROW_RECOVERY_TEST_SECOND_VOLUME to a writable directory on a second fixed NTFS volume")
	}
	appData := t.TempDir()
	t.Setenv("LOCALAPPDATA", appData)
	path, canonical := secondVolumeWorkspace(t, base, appData)
	fileName := filepath.Join(path, "note.txt")
	dirName := filepath.Join(path, "folder")
	if err := os.Mkdir(dirName, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{fileName, filepath.Join(dirName, "child.txt")} {
		if err := os.WriteFile(name, []byte("recover this"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, original := range []string{fileName, dirName} {
		before := recoveryPathIdentity(t, original)
		item := quarantineTestEntry(t, path, filepath.Base(original))
		t.Cleanup(func() {
			if _, err := os.Lstat(item.Payload); err == nil {
				if err := Restore(path, item.ID); err != nil {
					t.Error(err)
				}
			} else if !errors.Is(err, fs.ErrNotExist) {
				t.Error(err)
			}
		})
		if within(canonical, item.Payload) || recoveryPathIdentity(t, item.Payload) != before {
			t.Fatalf("quarantine did not preserve the source identity outside the workspace: %+v", item)
		}
		if _, err := os.Lstat(original); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("original after quarantine: %v", err)
		}
		items, err := List(path)
		if err != nil || len(items) != 1 || items[0] != item {
			t.Fatalf("reopened recovery items = %+v, %v", items, err)
		}
		checkReplacedStoreIdentity(t, path, appData, item)
		if err := Restore(path, item.ID); err != nil {
			t.Fatal(err)
		}
		if recoveryPathIdentity(t, original) != before {
			t.Fatalf("restore changed the original identity: %s", original)
		}
	}
	wantRecoveryContents(t, fileName, "recover this")
	wantRecoveryContents(t, filepath.Join(dirName, "child.txt"), "recover this")
	if items, err := List(path); err != nil || len(items) != 0 {
		t.Fatalf("recovery after restore = %+v, %v", items, err)
	}
}

func secondVolumeWorkspace(t *testing.T, base, appData string) (string, string) {
	t.Helper()
	path, err := os.MkdirTemp(base, "huncrow-recovery-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(path); err != nil {
			t.Error(err)
		}
	})
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := rootVolumePath(root)
	if err = errors.Join(err, root.Close()); err != nil {
		t.Fatal(err)
	}
	volume := filepath.VolumeName(canonical)
	if recoveryPathIdentity(t, path).Volume == recoveryPathIdentity(t, appData).Volume {
		t.Fatal("the test requires a volume distinct from LOCALAPPDATA")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	storePath := volumeStorePath(volume+`\`, user.User.Sid)
	if _, err := os.Lstat(storePath); errors.Is(err, fs.ErrNotExist) {
		t.Cleanup(func() {
			if err := os.Remove(storePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Error(err)
			}
		})
	} else if err != nil {
		t.Fatal(err)
	}
	return path, canonical
}

func checkReplacedStoreIdentity(t *testing.T, root, appData string, item Item) {
	t.Helper()
	path := filepath.Join(appData, storeName, item.ID, recordName)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var r record
	if err := json.Unmarshal(original, &r); err != nil || r.Version != 2 || r.Location == nil {
		t.Fatalf("external volume manifest = %+v, %v", r, err)
	}
	r.Location.Store.Index++
	changed, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Error(err)
		}
	}()
	if items, err := List(root); err == nil || len(items) != 0 {
		t.Fatalf("replaced store listed = %+v, %v", items, err)
	}
	if err := Restore(root, item.ID); err == nil {
		t.Fatal("restored from a store with the wrong identity")
	}
	if _, err := os.Lstat(item.Payload); err != nil {
		t.Fatalf("payload after refused restore: %v", err)
	}
}

func TestWindowsRecoveryRetainsOriginalIfStoreIsUnsafe(t *testing.T) {
	appData := t.TempDir()
	t.Setenv("LOCALAPPDATA", appData)
	if err := os.Mkdir(filepath.Join(appData, storeName), 0o700); err != nil {
		t.Fatal(err)
	}
	path := t.TempDir()
	name := "note.txt"
	if err := os.WriteFile(filepath.Join(path, name), []byte("keep this"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil {
		t.Fatal(err)
	}
	if item, err := Quarantine(root, name, info); err == nil || item.ID != "" {
		t.Fatalf("quarantine with unsafe storage = %+v, %v", item, err)
	}
	wantRecoveryContents(t, filepath.Join(path, name), "keep this")
}

func TestWindowsRecoveryChecksVolumeRootPermissions(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		dacl string
		safe bool
	}{
		{"create without delete", "D:(A;;FA;;;BA)(A;;0x4;;;AU)(A;OICIIO;FA;;;AU)", true},
		{"delete child", "D:(A;;0x40;;;AU)", false},
		{"grant full control", "D:(A;;GA;;;WD)", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sd, err := windows.SecurityDescriptorFromString(tc.dacl)
			if err != nil {
				t.Fatal(err)
			}
			dacl, _, err := sd.DACL()
			if err != nil {
				t.Fatal(err)
			}
			if err := checkVolumeRootACL(dacl, user.User.Sid); (err == nil) != tc.safe {
				t.Fatalf("volume ACL check = %v, want safe = %t", err, tc.safe)
			}
		})
	}
}

func recoveryPathIdentity(t *testing.T, path string) fileIdentity {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := identify(file)
	if err = errors.Join(err, file.Close()); err != nil {
		t.Fatal(err)
	}
	return identity
}
