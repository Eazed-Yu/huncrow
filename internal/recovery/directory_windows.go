package recovery

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const storeName = "Huncrow-Recovery"

func openStore(create bool) (*os.Root, error) {
	base, err := os.UserCacheDir() // LOCALAPPDATA, the per-user local profile.
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(base) {
		return nil, errors.New("recovery: LOCALAPPDATA is not absolute")
	}
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return nil, err
	}
	volume := filepath.VolumeName(base)
	if len(volume) != 2 || volume[1] != ':' {
		return nil, errors.New("recovery: the storage path is not on a local drive")
	}
	if err := checkFixedDrive(volume + `\`); err != nil {
		return nil, err
	}
	return openPrivateStore(filepath.Join(base, storeName), create)
}

func openPrivateStore(path string, create bool) (_ *os.Root, err error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sid := user.User.Sid
	nativePath, err := windows.UTF16PtrFromString(`\\?\` + strings.TrimPrefix(path, `\\?\`))
	if err != nil {
		return nil, err
	}
	if create {
		if err := createPrivateStore(nativePath, sid); err != nil {
			return nil, err
		}
	}
	handle, err := windows.CreateFile(nativePath, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open recovery store", Path: path, Err: err}
	}
	defer func() { err = errors.Join(err, windows.CloseHandle(handle)) }()
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return nil, err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != windows.FILE_ATTRIBUTE_DIRECTORY {
		return nil, fmt.Errorf("recovery: storage path is not a plain directory: %s", path)
	}
	if err := checkStoreOwner(handle, sid); err != nil {
		return nil, fmt.Errorf("recovery: %s: %w", path, err)
	}
	store, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	if err := verifyStoreIdentity(store, identity(&info)); err != nil {
		return nil, errors.Join(err, store.Close())
	}
	return store, nil
}

func verifyStoreIdentity(store *os.Root, expected fileIdentity) error {
	actual, err := storeIdentity(store)
	if err == nil && actual != expected {
		return errors.New("recovery: storage directory has been replaced")
	}
	return err
}

func storeIdentity(store *os.Root) (_ fileIdentity, err error) {
	dir, err := store.Open(".")
	if err != nil {
		return fileIdentity{}, err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	return identify(dir)
}

func createPrivateStore(path *uint16, sid *windows.SID) error {
	descriptor, err := windows.SecurityDescriptorFromString(
		"O:" + sid.String() + "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;" + sid.String() + ")")
	if err != nil {
		return err
	}
	attrs := windows.SecurityAttributes{SecurityDescriptor: descriptor}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	err = windows.CreateDirectory(path, &attrs)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return nil
	}
	return err
}

func checkStoreOwner(handle windows.Handle, sid *windows.SID) error {
	info, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := info.Owner()
	if err != nil {
		return err
	}
	flags, _, err := info.Control()
	if err != nil {
		return err
	}
	if owner == nil || !owner.Equals(sid) || flags&windows.SE_DACL_PROTECTED == 0 {
		return errors.New("recovery store does not have private access permissions")
	}
	return checkStoreACL(info, sid)
}

func checkStoreACL(info *windows.SECURITY_DESCRIPTOR, sid *windows.SID) error {
	dacl, _, err := info.DACL()
	if err != nil {
		return err
	}
	if dacl == nil || dacl.AceCount == 0 {
		return errors.New("recovery store has no private access list")
	}
	inherits := false
	for i := uint16(0); i < dacl.AceCount; i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, uint32(i), &ace); err != nil {
			return err
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return errors.New("recovery store has unexpected access rules")
		}
		account := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !account.Equals(sid) && !account.IsWellKnown(windows.WinLocalSystemSid) {
			return errors.New("recovery store grants access outside the current account and system")
		}
		const childAccess = windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE | windows.NO_PROPAGATE_INHERIT_ACE
		if account.Equals(sid) && ace.Header.AceFlags&childAccess == windows.OBJECT_INHERIT_ACE|windows.CONTAINER_INHERIT_ACE {
			inherits = true
		}
	}
	if !inherits {
		return errors.New("recovery store does not pass private permissions to its entries")
	}
	return nil
}
