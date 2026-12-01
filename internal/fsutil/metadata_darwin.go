package fsutil

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"syscall"

	"github.com/ebitengine/purego"
)

const (
	aclTypeExtended = 0x100
	copyfileACL     = 1 << 0
	copyfileXattr   = 1 << 2
)

var darwinMetadata = syncMetadataBindings()

func syncMetadataBindings() (calls struct {
	errno     func() *int32
	aclInit   func(int32) uintptr
	aclSetFD  func(int32, uintptr, int32) int32
	aclFree   func(uintptr) int32
	fcopyfile func(int32, int32, uintptr, uint32) int32
}) {
	purego.RegisterLibFunc(&calls.errno, purego.RTLD_DEFAULT, "__error")
	purego.RegisterLibFunc(&calls.aclInit, purego.RTLD_DEFAULT, "acl_init")
	purego.RegisterLibFunc(&calls.aclSetFD, purego.RTLD_DEFAULT, "acl_set_fd_np")
	purego.RegisterLibFunc(&calls.aclFree, purego.RTLD_DEFAULT, "acl_free")
	purego.RegisterLibFunc(&calls.fcopyfile, purego.RTLD_DEFAULT, "fcopyfile")
	return calls
}

func clearStageACL(file *os.File) (err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	acl := darwinMetadata.aclInit(0)
	if acl == 0 {
		return syscall.Errno(*darwinMetadata.errno())
	}
	defer func() {
		if darwinMetadata.aclFree(acl) != 0 {
			err = errors.Join(err, syscall.Errno(*darwinMetadata.errno()))
		}
	}()
	if darwinMetadata.aclSetFD(int32(file.Fd()), acl, aclTypeExtended) != 0 {
		err = syscall.Errno(*darwinMetadata.errno())
		if !errors.Is(err, syscall.ENOTSUP) && !errors.Is(err, syscall.EOPNOTSUPP) {
			return err
		}
	}
	return nil
}

func copyStageMetadata(file, original *os.File) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if darwinMetadata.fcopyfile(int32(original.Fd()), int32(file.Fd()), 0, copyfileACL|copyfileXattr) != 0 {
		return syscall.Errno(*darwinMetadata.errno())
	}
	return nil
}

func atomicMetadataVersion(_ *os.File, info fs.FileInfo) ([2]int64, error) {
	ct := info.Sys().(*syscall.Stat_t).Ctimespec
	return [2]int64{ct.Sec, ct.Nsec}, nil
}
