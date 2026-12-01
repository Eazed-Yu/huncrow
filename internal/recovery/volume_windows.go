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

const volumePrefix = `\\?\Volume`

type volumeLocation struct {
	// The GUID identifies the mount and Store binds the locator to the
	// verified directory on it, independently of drive letter assignments.
	GUID  string
	Store fileIdentity
}

func sourcePath(parent *os.File, name string) (string, error) {
	var flags uint32
	var format [32]uint16
	if err := windows.GetVolumeInformationByHandle(windows.Handle(parent.Fd()), nil, 0, nil, nil, &flags, &format[0], uint32(len(format))); err != nil {
		return "", err
	}
	// The 64-bit file index used by the manifests is guaranteed unique on NTFS.
	if windows.UTF16ToString(format[:]) != "NTFS" || flags&windows.FILE_PERSISTENT_ACLS == 0 || flags&windows.FILE_READ_ONLY_VOLUME != 0 {
		return "", errors.New("recovery: source must be on a writable NTFS volume with persistent ACLs")
	}
	path, err := volumePath(parent)
	if err != nil {
		return "", err
	}
	if err := checkFixedDrive(filepath.VolumeName(path) + `\`); err != nil {
		return "", err
	}
	return filepath.Join(path, name), nil
}

func volumePath(file *os.File) (string, error) {
	const volumeNameGUID = 1 // VOLUME_NAME_GUID | FILE_NAME_NORMALIZED
	buf := make([]uint16, windows.MAX_PATH)
	for {
		n, err := windows.GetFinalPathNameByHandle(windows.Handle(file.Fd()), &buf[0], uint32(len(buf)), volumeNameGUID)
		if err != nil {
			return "", fmt.Errorf("recovery: resolve local volume for %s: %w", file.Name(), err)
		}
		if n < uint32(len(buf)) {
			path := windows.UTF16ToString(buf[:n])
			if !validVolumeGUID(pathVolumeGUID(path)) {
				return "", errors.New("recovery: expected a local volume GUID path")
			}
			return path, nil
		}
		buf = make([]uint16, n)
	}
}

func rootVolumePath(root *os.Root) (_ string, err error) {
	dir, err := root.Open(".")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	return volumePath(dir)
}

func pathVolumeGUID(path string) string {
	return strings.TrimPrefix(filepath.VolumeName(path), volumePrefix)
}

func validVolumeGUID(value string) bool {
	if len(value) != 38 || value[0] != '{' || value[37] != '}' {
		return false
	}
	guid, err := windows.GUIDFromString(value)
	return err == nil && strings.EqualFold(guid.String(), value)
}

func volumeStorePath(volume string, sid *windows.SID) string {
	return volume + storeName + "-" + sid.String()
}

func externalStore(workspace *os.Root, source string) (*os.Root, error) {
	workspacePath, err := rootVolumePath(workspace)
	if err != nil {
		return nil, err
	}
	volume := filepath.VolumeName(source) + `\`
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	path := volumeStorePath(volume, user.User.Sid)
	if overlaps(path, workspacePath) || overlaps(path, source) {
		return nil, errors.New("recovery: no separate recovery location outside the workspace on this volume")
	}
	if err := checkVolumeRoot(volume, user.User.Sid); err != nil {
		return nil, fmt.Errorf("recovery: %s: %w", volume, err)
	}
	return openPrivateStore(path, true)
}

func openVolumeStore(guid string) (*os.Root, error) {
	if !validVolumeGUID(guid) {
		return nil, errors.New("recovery: invalid storage volume GUID")
	}
	volume := volumePrefix + guid + `\`
	if err := checkFixedDrive(volume); err != nil {
		return nil, err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return openPrivateStore(volumeStorePath(volume, user.User.Sid), false)
}

func checkFixedDrive(volume string) error {
	drive, err := windows.UTF16PtrFromString(volume)
	if err != nil {
		return err
	}
	if windows.GetDriveType(drive) != windows.DRIVE_FIXED {
		return fmt.Errorf("recovery: %s is not an available fixed drive", volume)
	}
	return nil
}

// A grant of DELETE_CHILD on the volume root can bypass the store's DACL
// when renaming it. Allow destructive grants only to trusted accounts.
func checkVolumeRoot(volume string, sid *windows.SID) (err error) {
	path, err := windows.UTF16PtrFromString(volume)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(path, windows.READ_CONTROL, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, windows.CloseHandle(handle)) }()
	sd, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	if owner == nil || !trustedVolumeAccount(owner, sid) {
		return errors.New("volume root is not owned by the current account or system administrators")
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if dacl == nil {
		return errors.New("volume root has unrestricted permissions")
	}
	return checkVolumeRootACL(dacl, sid)
}

func checkVolumeRootACL(dacl *windows.ACL, sid *windows.SID) error {
	const fileDeleteChild = 0x0040
	const destructive = fileDeleteChild | windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_ALL
	for i := uint16(0); i < dacl.AceCount; i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, uint32(i), &ace); err != nil {
			return err
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 || ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return errors.New("volume root has unsupported access rules")
		}
		if ace.Mask&destructive != 0 && !trustedVolumeAccount((*windows.SID)(unsafe.Pointer(&ace.SidStart)), sid) {
			return errors.New("volume root permits other accounts to remove or rename recovery storage")
		}
	}
	return nil
}

func trustedVolumeAccount(account, sid *windows.SID) bool {
	return account.Equals(sid) || account.IsWellKnown(windows.WinLocalSystemSid) || account.IsWellKnown(windows.WinBuiltinAdministratorsSid)
}

func overlaps(first, second string) bool {
	return within(first, second) || within(second, first)
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}
