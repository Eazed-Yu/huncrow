package recovery

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

type fileIdentity struct {
	Volume uint32
	Index  uint64
}

func identify(file *os.File) (fileIdentity, error) {
	var data windows.ByHandleFileInformation
	err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &data)
	return identity(&data), err
}

func identity(data *windows.ByHandleFileInformation) fileIdentity {
	return fileIdentity{
		Volume: data.VolumeSerialNumber,
		Index:  uint64(data.FileIndexHigh)<<32 | uint64(data.FileIndexLow),
	}
}

func checkedParent(root *os.Root, name string) (*os.File, error) {
	path := filepath.Dir(name)
	want, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !want.IsDir() {
		return nil, fmt.Errorf("recovery: parent is not a directory: %s", path)
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	actual, err := file.Stat()
	if err == nil && !os.SameFile(want, actual) {
		err = fmt.Errorf("recovery: parent changed: %s", path)
	}
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return file, nil
}

func openEntry(parent *os.File, name string) (*os.File, error) {
	ntName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return nil, err
	}
	attributes := windows.OBJECT_ATTRIBUTES{
		RootDirectory: windows.Handle(parent.Fd()),
		ObjectName:    ntName,
		Attributes:    windows.OBJ_CASE_INSENSITIVE,
	}
	attributes.Length = uint32(unsafe.Sizeof(attributes))
	var handle windows.Handle
	err = windows.NtCreateFile(&handle, windows.DELETE|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		&attributes, &windows.IO_STATUS_BLOCK{}, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, windows.FILE_OPEN,
		windows.FILE_OPEN_REPARSE_POINT|windows.FILE_OPEN_FOR_BACKUP_INTENT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open for recovery move", Path: name, Err: windowsErr(err)}
	}
	return os.NewFile(uintptr(handle), name), nil
}

func unchanged(file *os.File, expected fs.FileInfo) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, expected) || info.Size() != expected.Size() ||
		!info.ModTime().Equal(expected.ModTime()) || info.Mode() != expected.Mode() {
		return errors.New("recovery: source changed before it could be moved")
	}
	if !info.IsDir() && !info.Mode().IsRegular() && info.Mode()&fs.ModeSymlink == 0 {
		return errors.New("recovery: source is not a file, directory or symbolic link")
	}
	return nil
}

// The zero ReplaceIfExists field makes the destination check atomic with
// the move. Both handles stay bound to the entries selected before the move.
func moveNoReplace(source, destination *os.File, name string) error {
	type renameInformation struct {
		ReplaceIfExists byte
		RootDirectory   windows.Handle
		FileNameLength  uint32
		FileName        [windows.MAX_PATH]uint16
	}
	text, err := windows.UTF16FromString(name)
	if err != nil {
		return err
	}
	info := renameInformation{RootDirectory: windows.Handle(destination.Fd())}
	if len(text) > len(info.FileName) {
		return errors.New("recovery: rename destination is too long")
	}
	copy(info.FileName[:], text)
	info.FileNameLength = uint32((len(text) - 1) * 2)
	err = windows.NtSetInformationFile(windows.Handle(source.Fd()), &windows.IO_STATUS_BLOCK{},
		(*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), windows.FileRenameInformation)
	runtime.KeepAlive(source)
	runtime.KeepAlive(destination)
	return windowsErr(err)
}

func windowsErr(err error) error {
	if status, ok := err.(windows.NTStatus); ok {
		return status.Errno()
	}
	return err
}
