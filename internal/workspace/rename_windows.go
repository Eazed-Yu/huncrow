package workspace

import (
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const renameDirFlags = os.O_RDONLY

func renameAtNoReplace(source *os.File, from string, target *os.File, to string) error {
	name, err := windows.NewNTUnicodeString(from)
	if err != nil {
		return err
	}
	attributes := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(source.Fd()), ObjectName: name}
	attributes.Length = uint32(unsafe.Sizeof(attributes))
	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&handle, windows.DELETE|windows.SYNCHRONIZE, &attributes, &status,
		nil, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		windows.FILE_OPEN, windows.FILE_OPEN_REPARSE_POINT|windows.FILE_OPEN_FOR_BACKUP_INTENT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if err != nil {
		return renameStatus(err)
	}
	defer windows.CloseHandle(handle)

	// FILE_RENAME_INFORMATION with ReplaceIfExists set to zero.
	info := struct {
		ReplaceIfExists byte
		RootDirectory   windows.Handle
		FileNameLength  uint32
		FileName        [windows.MAX_PATH]uint16
	}{RootDirectory: windows.Handle(target.Fd())}
	leaf, err := windows.UTF16FromString(to)
	if err != nil {
		return err
	}
	if len(leaf) > len(info.FileName) {
		return syscall.ENAMETOOLONG
	}
	info.FileNameLength = uint32(2 * (len(leaf) - 1))
	copy(info.FileName[:], leaf)
	err = windows.NtSetInformationFile(handle, &status, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), windows.FileRenameInformation)
	return renameStatus(err)
}

func renameStatus(err error) error {
	if status, ok := err.(windows.NTStatus); ok {
		return status.Errno()
	}
	return err
}
